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
func isOpenAIUpstreamBalanceError(status int, body []byte) bool {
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
		if strings.EqualFold(code, "insufficient_balance") || strings.EqualFold(code, "insufficient_account_balance") {
			return true
		}
		if !strings.EqualFold(strings.TrimSpace(gjson.GetBytes(body, prefix+"type").String()), "billing_error") {
			continue
		}
		msg := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(gjson.GetBytes(body, prefix+"message").String()), "."))
		switch msg {
		case "insufficient balance", "insufficient account balance", "余额不足", "账户余额不足", "账号余额不足":
			return true
		}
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
	s.notifyAccountSchedulingBlocked(a, time.Time{}, "upstream_balance")
	repo, ok := s.accountRepo.(balanceCheckRepository)
	if !ok {
		slog.Error("upstream balance checks unavailable", "account_id", a.ID)
		return
	}
	if len(model) > 200 || strings.ContainsAny(model, "\r\n\x00") || isOpenAIImageModel(model) {
		model = ""
	}
	if err := repo.PauseForUpstreamBalance(ctx, a.ID, model); err != nil {
		slog.Error("cannot pause account for upstream balance", "account_id", a.ID, "error", err)
	}
}

// Reuse the normal OpenAI connectivity test with a fixed text-only prompt.
// Never send the failed user's body or headers. Do not use /models as proof
// of recovered billing, since many upstreams serve it even at zero balance.
const balanceProbeKey = "sub2api.balance_recovery"

func (s *AccountTestService) checkBalanceConnection(ctx context.Context, check UpstreamBalanceCheck) bool {
	a, err := s.accountRepo.GetByID(ctx, check.AccountID)
	if err != nil || a == nil || a.Platform != PlatformOpenAI || !a.Schedulable || a.Status != StatusError || a.ErrorMessage != UpstreamBalancePauseReason {
		return false
	}
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = (&http.Request{}).WithContext(ctx)
	c.Set(balanceProbeKey, true)
	return s.testOpenAIAccountConnection(c, a, check.Model, "Reply with OK.", AccountTestModeDefault) == nil && ctx.Err() == nil
}

// Some relays return JSON even when stream=true. A 200 status, a keepalive
// or a bare [DONE] does not establish that the model actually completed.
func validateBalanceProbe(resp *http.Response, chat bool) error {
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
				if !probeHasError(result) && probeFinished(result, chat, false) {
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
		if probeFinished(event, chat, true) {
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

func probeFinished(event gjson.Result, chat, stream bool) bool {
	if chat {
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
