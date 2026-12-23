package service

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// Only used at the provider response boundary. A local auth/billing rejection
// can have the very same JSON, but never passes through this path.
func isUpstreamBalanceError(status int, body []byte) bool {
	switch status {
	case http.StatusBadRequest, http.StatusPaymentRequired, http.StatusForbidden:
	default:
		return false
	}
	if !gjson.ValidBytes(body) {
		return false
	}
	for _, prefix := range []string{"", "error.", "response.error."} {
		code := strings.TrimSpace(gjson.GetBytes(body, prefix+"code").String())
		switch strings.ToLower(code) {
		case "insufficient_balance", "insufficient_account_balance", "insufficient_credit", "credit_balance_too_low":
			return true
		}
		kind := strings.ToLower(strings.TrimSpace(gjson.GetBytes(body, prefix+"type").String()))
		msg := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(gjson.GetBytes(body, prefix+"message").String()), "."))
		if status == 400 && kind == "invalid_request_error" && (msg == "your credit balance is too low to access the anthropic api" ||
			strings.HasPrefix(msg, "your credit balance is too low to access the anthropic api. please go to plans & billing")) {
			return true
		}
		if kind == "billing_error" || kind == "insufficient_balance" || (status == http.StatusPaymentRequired && kind == "unknown_error") {
			switch msg {
			case "insufficient balance", "insufficient account balance", "余额不足", "账户余额不足", "账号余额不足", "insufficient credit balance":
				return true
			}
		}
	}
	return false
}

// Read only candidate HTTP failures. Restore the body for the existing error
// handlers when this is an unrelated 400/402/403 (e.g. an OAuth permission error).
func (s *GatewayService) checkBalanceBeforeRetry(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, model string) *UpstreamFailoverError {
	if s.rateLimitService == nil || resp == nil || resp.Body == nil || (resp.StatusCode != 400 && resp.StatusCode != 402 && resp.StatusCode != 403) {
		return nil
	}
	body, err := s.readUpstreamErrorBody(resp)
	_ = resp.Body.Close()
	resp.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		return nil
	}
	return s.rateLimitService.balanceFailover(ctx, c, account, resp, body, model)
}

func (s *RateLimitService) balanceFailover(ctx context.Context, c *gin.Context, account *Account, resp *http.Response, body []byte, model string) *UpstreamFailoverError {
	if s == nil || !balanceProbeSupported(account) || !isUpstreamBalanceError(resp.StatusCode, body) {
		return nil
	}
	s.pauseForBalance(ctx, account, model)
	appendOpsUpstreamError(c, OpsUpstreamErrorEvent{
		Platform: account.Platform, AccountID: account.ID, AccountName: account.Name, UpstreamStatusCode: resp.StatusCode,
		UpstreamRequestID: resp.Header.Get("x-request-id"), Kind: "failover", Message: sanitizeUpstreamErrorMessage(extractUpstreamErrorMessage(body)),
	})
	return &UpstreamFailoverError{StatusCode: resp.StatusCode, ResponseBody: body, NextAccountAction: NextAccountRetry, Scope: GatewayFailureScopeAccount,
		ClientStatusCode: http.StatusBadGateway, ClientMessage: "Upstream service temporarily unavailable"}
}

func balanceProbeSupported(a *Account) bool {
	if a == nil {
		return false
	}
	switch a.Platform {
	case PlatformOpenAI, PlatformAnthropic, PlatformGemini, PlatformAntigravity, PlatformGrok, PlatformKimi, PlatformZhipu, PlatformDeepseek:
		return true
	}
	return false
}

const UpstreamBalancePauseReason = "上游余额不足，已暂停调度，每分钟自动检测，成功后恢复"

type UpstreamBalanceCheck struct {
	AccountID int64
	Model     string
	Lease     time.Time
}

type balanceCheckRepository interface {
	PauseForUpstreamBalance(context.Context, int64, string) error
	ClaimUpstreamBalanceChecks(context.Context, int) ([]UpstreamBalanceCheck, error)
	CompleteUpstreamBalanceCheck(context.Context, UpstreamBalanceCheck) (bool, error)
}

func (s *RateLimitService) pauseForBalance(ctx context.Context, a *Account, model string) {
	if !balanceProbeSupported(a) {
		return
	}
	ctx, cancel := openAIAccountStateContext(ctx)
	defer cancel()
	s.notifyAccountSchedulingBlocked(a, time.Time{}, "upstream_balance")
	repo, ok := s.accountRepo.(balanceCheckRepository)
	if !ok {
		slog.Error("upstream balance checks unavailable", "account_id", a.ID)
		return
	}
	if !balanceTextModel(model) {
		model = ""
	}
	if err := repo.PauseForUpstreamBalance(ctx, a.ID, model); err != nil {
		slog.Error("cannot pause account for upstream balance", "account_id", a.ID, "error", err)
	}
}

func balanceTextModel(model string) bool {
	name := strings.ToLower(model)
	if len(name) > 200 || strings.ContainsAny(name, "\r\n\x00?#") || isOpenAIImageModel(name) || isGrokImageGenerationModel(name) || isGrokVideoGenerationModel(name) {
		return false
	}
	for _, part := range []string{"image", "imagine", "video", "audio", "tts", "embedding", "realtime", "imagen", "veo-", "banana"} {
		if strings.Contains(name, part) {
			return false
		}
	}
	return true
}

// Reuse the normal provider connectivity tests with a fixed text-only prompt.
// Never send the failed user's body or headers. Do not use /models as proof
// of recovered billing, since many upstreams serve it even at zero balance.
const balanceProbeKey = "sub2api.balance_recovery"

func (s *AccountTestService) checkBalanceConnection(ctx context.Context, check UpstreamBalanceCheck) bool {
	a, err := s.accountRepo.GetByID(ctx, check.AccountID)
	if err != nil || !balanceProbeSupported(a) || a.IsSyntheticUITest() || !a.Schedulable || a.Status != StatusError || a.ErrorMessage != UpstreamBalancePauseReason {
		return false
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = (&http.Request{}).WithContext(ctx)
	c.Set(balanceProbeKey, true)
	model := check.Model
	if !balanceTextModel(model) {
		model = ""
	}
	if model == "" {
		switch a.Platform {
		case PlatformDeepseek:
			model = "deepseek-chat"
		case PlatformKimi:
			model = "kimi-k2.5"
		case PlatformZhipu:
			model = "glm-4.7"
		}
	}
	mode := AccountTestModeDefault
	if a.Platform == PlatformGrok {
		mode = AccountTestModeGrokText
	}
	return s.testProviderConnection(c, a, model, "Reply with OK.", mode, AccountTestOptions{}) == nil && ctx.Err() == nil
}

// Some relays return JSON even when stream=true. A 200 status, a keepalive
// or a bare [DONE] does not establish that the model actually completed.
func validateBalanceProbe(resp *http.Response, chat bool) error {
	protocol := APIProtocolResponses
	if chat {
		protocol = APIProtocolChatCompletions
	}
	return validateProviderProbe(resp, protocol)
}

func validateProviderProbe(resp *http.Response, protocol string) error {
	incomplete := errors.New("upstream balance probe did not complete")
	if resp.StatusCode != http.StatusOK {
		return incomplete
	}
	body := bufio.NewReader(io.LimitReader(resp.Body, (1<<20)+1))
	// Only the response body determines the format. Several OpenAI-compatible
	// providers send event streams with a JSON content type.
	for {
		b, err := body.ReadByte()
		if err != nil {
			return incomplete
		}
		if b == ' ' || b == '\n' || b == '\r' || b == '\t' {
			continue
		}
		if err := body.UnreadByte(); err != nil {
			return incomplete
		}
		if b == '{' {
			payload, err := io.ReadAll(body)
			if err == nil && len(payload) <= 1<<20 && gjson.ValidBytes(payload) {
				result := gjson.ParseBytes(payload)
				if !probeHasError(result) && probeFinished(result, protocol, false) {
					return nil
				}
			}
			return incomplete
		}
		break
	}
	scanner := bufio.NewScanner(body)
	scanner.Buffer(make([]byte, 4096), 1<<20)
	for scanner.Scan() {
		payload, data := bytes.CutPrefix(bytes.TrimSpace(scanner.Bytes()), []byte("data:"))
		if !data {
			continue
		}
		payload = bytes.TrimSpace(payload)
		if !gjson.ValidBytes(payload) {
			return incomplete
		}
		event := gjson.ParseBytes(payload)
		if probeHasError(event) {
			return incomplete
		}
		if probeFinished(event, protocol, true) {
			return nil
		}
	}
	return incomplete
}

func probeHasError(event gjson.Result) bool {
	switch event.Get("type").String() {
	case "error", "response.failed", "response.incomplete":
		return true
	}
	return event.Get("error").Type != gjson.Null || event.Get("response.error").Type != gjson.Null
}

func probeFinished(event gjson.Result, protocol string, stream bool) bool {
	switch protocol {
	case APIProtocolAnthropic:
		if stream {
			return event.Get("type").String() == "message_stop"
		}
		return event.Get("content.0.text").String() != "" && event.Get("stop_reason").String() != ""
	case PlatformGemini:
		if response := event.Get("response"); response.IsObject() {
			event = response
		}
		switch event.Get("candidates.0.finishReason").String() {
		case "STOP", "MAX_TOKENS":
			return true
		}
		return false
	case APIProtocolChatCompletions:
		switch event.Get("choices.0.finish_reason").String() {
		case "stop", "length":
			return true
		}
		return false
	}
	if !stream {
		return event.Get("status").String() == "completed"
	}
	switch event.Get("type").String() {
	case "response.completed", "response.done":
		status := event.Get("response.status")
		return !status.Exists() || status.String() == "completed"
	}
	return false
}

func (s *ScheduledTestRunnerService) runBalanceChecks() {
	if s.rateLimitSvc == nil || s.accountTestSvc == nil {
		return
	}
	repo, ok := s.rateLimitSvc.accountRepo.(balanceCheckRepository)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 35*time.Second)
	defer cancel()
	checks, err := repo.ClaimUpstreamBalanceChecks(ctx, scheduledTestDefaultMaxWorkers)
	if err != nil {
		slog.Error("cannot claim balance checks", "error", err)
		return
	}
	var wg sync.WaitGroup
	for _, check := range checks {
		wg.Go(func() {
			work, stop := context.WithTimeout(ctx, 25*time.Second)
			defer stop()
			if !s.accountTestSvc.checkBalanceConnection(work, check) {
				return
			}
			restored, err := repo.CompleteUpstreamBalanceCheck(ctx, check)
			if err != nil {
				slog.Warn("cannot restore upstream account", "account_id", check.AccountID, "error", err)
				return
			}
			if restored {
				s.rateLimitSvc.notifyAccountSchedulingBlockCleared(check.AccountID)
				slog.Info("upstream balance recovered", "account_id", check.AccountID)
			}
		})
	}
	wg.Wait()
}
