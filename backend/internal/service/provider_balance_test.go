//go:build unit

package service

import (
	"context"
	"io"
	"net/http"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/stretchr/testify/require"
)

type probeUpstream struct{ queuedHTTPUpstream }

func (u *probeUpstream) Do(req *http.Request, proxy string, id int64, concurrency int) (*http.Response, error) {
	return u.DoWithTLS(req, proxy, id, concurrency, nil)
}

func TestProviderBalanceErrorSpecificity(t *testing.T) {
	require.True(t, isUpstreamBalanceError(402, []byte(`{"error":{"type":"unknown_error","message":"Insufficient Balance"}}`)))
	require.True(t, isUpstreamBalanceError(400, []byte(`{"error":{"type":"invalid_request_error","message":"Your credit balance is too low to access the Anthropic API. Please go to Plans & Billing to upgrade or purchase credits."}}`)))
	require.False(t, isUpstreamBalanceError(402, []byte(`{"error":{"message":"insufficient balance"}}`)))
	require.False(t, isUpstreamBalanceError(403, []byte(`{"error":{"type":"permission_error","message":"insufficient balance"}}`)))
}

func TestProviderBalanceRoutes(t *testing.T) {
	const anthropic = "data: {\"type\":\"message_stop\"}\n"
	const gemini = `{"candidates":[{"finishReason":"STOP"}]}`
	const chat = `{"choices":[{"finish_reason":"stop"}]}`
	const denied = `{"code":"INSUFFICIENT_BALANCE","message":"Insufficient account balance"}`
	for _, tc := range []struct{ platform, model, protocol, response string }{
		{PlatformAnthropic, "claude-sonnet-4-5", "", anthropic},
		{PlatformAntigravity, "gemini-2.5-flash", "", gemini},
		{PlatformGemini, "gemini-2.5-flash", "", gemini},
		{PlatformGrok, "grok-4", "", `{"status":"completed"}`},
		{PlatformKimi, "kimi-k2.5", APIProtocolAdaptive, chat},
		{PlatformZhipu, "glm-4.7", APIProtocolAnthropic, anthropic},
		{PlatformDeepseek, "deepseek-chat", APIProtocolChatCompletions, chat},
	} {
		t.Run(tc.platform, func(t *testing.T) {
			a := &Account{ID: 1, Platform: tc.platform, Type: AccountTypeAPIKey, Status: StatusActive, Schedulable: true,
				Credentials: map[string]any{"api_key": "mock", "pool_mode": true, "api_protocol": tc.protocol, "custom_error_codes_enabled": true, "custom_error_codes": []any{503}}}
			r := &balanceTestRepo{a: a}
			rl := &RateLimitService{accountRepo: r}
			ctx := context.Background()
			require.Equal(t, ErrorPolicyMatched, rl.CheckErrorPolicy(ctx, a, 403, []byte(denied)))
			switch tc.platform {
			case PlatformAnthropic:
				svc := &GatewayService{rateLimitService: rl}
				resp := newJSONResponse(403, `{"error":{"type":"permission_error"}}`)
				require.Nil(t, svc.checkBalanceBeforeRetry(ctx, nil, a, resp, tc.model))
				body, err := io.ReadAll(resp.Body)
				require.NoError(t, err)
				require.Contains(t, string(body), "permission_error")
				require.True(t, a.IsSchedulable())
				failure := svc.checkBalanceBeforeRetry(ctx, nil, a, newJSONResponse(403, denied), tc.model)
				require.NotNil(t, failure)
				require.True(t, failure.ShouldRetryNextAccount())
				require.False(t, failure.RetryableOnSameAccount)
			case PlatformGrok:
				g := &OpenAIGatewayService{rateLimitService: rl}
				require.True(t, g.shouldFailoverGrokUpstreamError(403, []byte(denied)))
				g.handleGrokAccountUpstreamError(withGrokTeamRateLimitModel(ctx, tc.model), a, 403, nil, []byte(denied))
			default:
				require.True(t, rl.HandleUpstreamError(ctx, a, 403, nil, []byte(denied), tc.model))
			}
			require.False(t, a.IsSchedulable())
			require.Equal(t, tc.model, r.pending[0].Model)
			up := &probeUpstream{}
			up.responses = []*http.Response{newJSONResponse(403, denied), newJSONResponse(200, denied), newJSONResponse(200, tc.response)}
			runner := &ScheduledTestRunnerService{rateLimitSvc: rl, accountTestSvc: &AccountTestService{accountRepo: r, cfg: &config.Config{}, httpUpstream: up}}
			for range 2 {
				runner.runBalanceChecks()
				require.False(t, a.IsSchedulable())
				require.Equal(t, UpstreamBalancePauseReason, a.ErrorMessage)
			}
			runner.runBalanceChecks()
			require.Len(t, up.requests, 3)
			require.True(t, a.IsSchedulable())
		})
	}
}
