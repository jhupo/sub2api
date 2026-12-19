//go:build unit

package service

import (
	"context"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/openai_compat"
	"github.com/stretchr/testify/require"
)

type balanceTestRepo struct {
	AccountRepository
	a       *Account
	pending []UpstreamBalanceCheck
}

func (r *balanceTestRepo) GetByID(context.Context, int64) (*Account, error) { return r.a, nil }

func (r *balanceTestRepo) PauseForUpstreamBalance(_ context.Context, id int64, model string) error {
	r.a.Status = StatusError
	r.a.ErrorMessage = UpstreamBalancePauseReason
	r.pending = []UpstreamBalanceCheck{{AccountID: id, Model: model}}
	return nil
}

func (r *balanceTestRepo) ClaimUpstreamBalanceChecks(context.Context, int) ([]UpstreamBalanceCheck, error) {
	return r.pending, nil
}

func (r *balanceTestRepo) CompleteUpstreamBalanceCheck(context.Context, UpstreamBalanceCheck) (bool, error) {
	r.a.Status = StatusActive
	r.pending = nil
	return true, nil
}

func TestOpenAIUpstreamBalanceRecovery(t *testing.T) {
	for _, body := range []string{
		`{"code":"INSUFFICIENT_BALANCE","message":"Insufficient account balance"}`,
		`{"error":{"type":"billing_error","message":"insufficient balance"}}`,
	} {
		a := &Account{ID: 11, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
			Credentials: map[string]any{"pool_mode": true, "api_key": "test", "base_url": "https://relay.example.org", "custom_error_codes_enabled": true, "custom_error_codes": []any{503}},
			Extra:       map[string]any{openai_compat.ExtraKeyResponsesSupported: true}}
		r := &balanceTestRepo{a: a}
		rl := &RateLimitService{accountRepo: r}
		gateway := &OpenAIGatewayService{rateLimitService: rl}
		rl.SetAccountRuntimeBlocker(gateway)
		require.True(t, shouldFailoverOpenAIPassthroughResponse(a, 403, []byte(body)))
		require.True(t, gateway.handleFailoverSideEffects(context.Background(), &http.Response{StatusCode: 403}, a, []byte(body), "gpt-6.3-astra"))
		fail := gateway.newOpenAIAccountFailoverError(a, 403, nil, []byte(body), "", true, true)
		require.False(t, fail.RetryableOnSameAccount)
		require.True(t, fail.ShouldRetryNextAccount())
		require.True(t, gateway.isOpenAIAccountRuntimeBlocked(a))
		require.False(t, gateway.isOpenAIAccountRuntimeBlocked(&Account{ID: 12, Platform: PlatformOpenAI}))
		require.False(t, a.IsSchedulable())
		up := &queuedHTTPUpstream{responses: []*http.Response{
			newJSONResponse(403, body), newJSONResponse(200, ""), newJSONResponse(200, "data: {\"type\":\"response.completed\"}\n\n")}}
		runner := &ScheduledTestRunnerService{rateLimitSvc: rl, accountTestSvc: &AccountTestService{cfg: &config.Config{}, accountRepo: r, httpUpstream: up}}
		for range 2 {
			runner.runBalanceChecks()
			require.False(t, a.IsSchedulable())
		}
		runner.runBalanceChecks()
		require.True(t, a.IsSchedulable())
		require.False(t, gateway.isOpenAIAccountRuntimeBlocked(a))
		require.Len(t, up.requests, 3)
	}
}

func TestOpenAIUpstreamBalanceProbeCompletion(t *testing.T) {
	for _, tc := range []struct {
		chat    bool
		body    string
		success bool
	}{
		{false, `{"status":"completed","error":null,"output":[]}`, true},
		{false, `{"status":"completed","error":{"code":"insufficient_balance"}}`, false},
		{false, `{"status":"failed"}`, false},
		{false, "data: {\"type\":\"response.done\",\"response\":{\"status\":\"failed\"}}\n", false},
		{false, "data: {\"type\":\"response.failed\"}\n\ndata: {\"type\":\"response.completed\"}\n", false},
		{false, "<html>Bad gateway</html>", false},
		{true, `{"choices":[{"finish_reason":"stop","message":{"content":"OK"}}]}`, true},
		{true, "data: {\"choices\":[{\"finish_reason\":\"stop\"}]}\n\ndata: [DONE]\n", true},
		{true, "data: [DONE]\n", false},
		{true, `{"error":{"message":"insufficient balance","type":"billing_error"}}`, false},
	} {
		resp := newJSONResponse(200, tc.body)
		err := validateBalanceProbe(resp, tc.chat)
		_ = resp.Body.Close()
		require.Equal(t, tc.success, err == nil, tc.body)
	}
}

func TestOpenAIUpstreamBalanceSpecificity(t *testing.T) {
	for _, body := range []string{
		`{"message":"Insufficient account balance"}`, `{"error":{"type":"invalid_request_error","message":"insufficient balance"}}`,
		`{"error":{"type":"billing_error","message":"unknown error: insufficient balance"}}`,
		`{"error":{"code":"insufficient_quota"}}`, `<html>insufficient balance</html>`,
	} {
		require.False(t, isOpenAIUpstreamBalanceError(403, []byte(body)))
	}
	event := []byte(`{"type":"response.failed","response":{"error":{"type":"billing_error","message":"insufficient balance"}}}`)
	require.True(t, openAIStreamFailedEventShouldFailover(event, "insufficient balance"))
	require.True(t, openAIStreamErrorEventShouldFailover(event, "insufficient balance"))
	require.False(t, isOpenAIUpstreamBalanceError(500, event))
}
