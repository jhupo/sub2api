package service

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Wei-Shaw/sub2api/internal/config"
	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
)

func mustRawJSON(t *testing.T, s string) json.RawMessage {
	t.Helper()
	return json.RawMessage(s)
}

func TestShouldAutoInjectPromptCacheKeyForCompat(t *testing.T) {
	for _, model := range []string{
		"gpt-6.1-sol", "openai/gpt-6.2-sol", "GPT-6.2_ASTRA", "gpt-6.3-astra",
		"gpt-4o", "MiniMax-M3", "future-text-model",
	} {
		require.True(t, shouldAutoInjectPromptCacheKeyForCompat(model), model)
		require.False(t, supportsOpenAICompatMessagesReplay(model), model)
	}
	for _, model := range []string{
		"", "  ", "openai/GPT_IMAGE_2", "grok-imagine", "dall-e-3", "imagen-4",
		"gemini-3-pro-image-preview", "flux-1", "nano-banana-pro",
	} {
		require.False(t, shouldAutoInjectPromptCacheKeyForCompat(model), model)
	}
}

func TestSupportsOpenAICompatMessagesReplay(t *testing.T) {
	for _, model := range []string{"gpt-5.5", "gpt-5.5-pro", "gpt-5.4", "gpt-5.4-mini", "gpt-5.2", "gpt-5.3", "gpt-5.3-codex", "gpt-5.3-codex-spark"} {
		require.True(t, supportsOpenAICompatMessagesReplay(model), model)
	}
	require.False(t, supportsOpenAICompatMessagesReplay("gpt-4o"))
}

func TestOpenAIPromptCacheFallbackAcrossIngress(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct{ path, model, ua string }{
		{"/v1/responses", "gpt-6.3-astra", "MiniMaxCode"},
		{"/v1/responses", "gpt-6.3-astra", "other-client/1.0"},
		{"/chat/completions", "gpt-6.1-sol", "deepseek-harness/0.3.0-rc.2"},
		{"/v1/chat/completions", "gpt-6.2-sol", "MiniMaxCode"},
		{"/v1/messages", "gpt-6.2-astra", "MiniMaxCode"},
	} {
		for _, kind := range []string{AccountTypeOAuth, AccountTypeAPIKey} {
			t.Run(tc.model+"/"+kind+"/"+tc.ua, func(t *testing.T) {
				account := &Account{
					ID: 51, Platform: PlatformOpenAI, Type: kind, Concurrency: 1,
					Credentials: map[string]any{"api_key": "sk-test", "access_token": "oauth-test", "chatgpt_account_id": "test-account"},
					Extra:       map[string]any{"openai_responses_supported": true},
				}
				forward := func(apiKeyID int64, extra string) (string, string) {
					t.Helper()
					upstream := &httpUpstreamRecorder{resp: openAICompatSSECompletedResponse("resp_1", tc.model)}
					svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
					field := "messages"
					if tc.path == "/v1/responses" {
						field = "input"
					}
					body := []byte(`{"model":"` + tc.model + `","stream":true,"` + field + `":[{"role":"user","content":"first prompt"}` + extra + `]}`)
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					c.Request = httptest.NewRequest(http.MethodPost, tc.path, nil)
					c.Request.Header.Set("User-Agent", tc.ua)
					c.Set("api_key", &APIKey{ID: apiKeyID})
					var err error
					switch tc.path {
					case "/v1/responses":
						_, err = svc.Forward(context.Background(), c, account, body)
					case "/v1/messages":
						_, err = svc.ForwardAsAnthropic(context.Background(), c, account, body, "", tc.model)
					default:
						_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", tc.model)
					}
					require.NoError(t, err)
					require.NotNil(t, upstream.lastReq)
					require.Equal(t, tc.model, gjson.GetBytes(upstream.lastBody, "model").String())
					require.False(t, gjson.GetBytes(upstream.lastBody, "previous_response_id").Exists())
					if extra != "" {
						require.Contains(t, string(upstream.lastBody), "first prompt")
						require.Contains(t, string(upstream.lastBody), "next turn")
					}
					return gjson.GetBytes(upstream.lastBody, "prompt_cache_key").String(), upstream.lastReq.Header.Get("session_id")
				}
				const extra = `,{"role":"assistant","content":"reply"},{"role":"user","content":"next turn"}`
				first, session := forward(7, "")
				second, nextSession := forward(7, extra)
				other, otherSession := forward(8, extra)
				if kind == AccountTypeOAuth && tc.path == "/v1/messages" {
					require.Empty(t, first, "Codex Messages bridge is header-only")
				} else {
					require.NotEmpty(t, first)
					require.NotEqual(t, first, other)
				}
				require.Equal(t, first, second)
				require.NotEmpty(t, session)
				require.Equal(t, session, nextSession)
				require.NotEqual(t, session, otherSession)
			})
		}
	}
}

func TestOpenAIPromptCacheFallbackOnlyBillsReportedReads(t *testing.T) {
	gin.SetMode(gin.TestMode)
	const model = "gpt-6.3-astra"
	for _, path := range []string{"/v1/responses", "/v1/chat/completions", "/v1/messages"} {
		t.Run(path, func(t *testing.T) {
			account := &Account{ID: 51, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1,
				Credentials: map[string]any{"api_key": "test"}, Extra: map[string]any{"openai_responses_supported": true}}
			key := &APIKey{ID: 7}
			upstream := &httpUpstreamRecorder{}
			repo := &openAIRecordUsageLogRepoStub{inserted: true}
			svc := newOpenAIRecordUsageServiceForTest(repo, &openAIRecordUsageUserRepoStub{}, &openAIRecordUsageSubRepoStub{}, nil)
			svc.httpUpstream = upstream
			var firstKey string
			// Reuse the same prefix and gateway after a hit to catch stale usage across requests.
			for _, tc := range []struct {
				name, details string
				read, write   int
			}{
				{"hit", `,"input_tokens_details":{"cached_tokens":8000}`, 8000, 0},
				{"miss", `,"input_tokens_details":{"cached_tokens":0}`, 0, 0},
				{"missing", "", 0, 0},
				{"write_only", `,"cache_creation_input_tokens":3000`, 0, 3000},
			} {
				t.Run(tc.name, func(t *testing.T) {
					usage := `{"input_tokens":10000,"output_tokens":2,"total_tokens":10002` + tc.details + `}`
					upstream.resp = openAICompatSSECompletedResponseWithUsage("resp_"+tc.name, model, usage)
					rec := httptest.NewRecorder()
					c, _ := gin.CreateTestContext(rec)
					c.Request = httptest.NewRequest(http.MethodPost, path, nil)
					c.Set("api_key", key)
					ctx := c.Request.Context()
					body := []byte(`{"model":"` + model + `","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
					var result *OpenAIForwardResult
					var err error
					var readPath string
					switch path {
					case "/v1/responses":
						result, err = svc.Forward(ctx, c, account, []byte(`{"model":"`+model+`","stream":true,"input":"hello"}`))
						readPath = "response.usage.input_tokens_details.cached_tokens"
					case "/v1/messages":
						result, err = svc.ForwardAsAnthropic(ctx, c, account, body, "", model)
						readPath = "usage.cache_read_input_tokens"
					default:
						result, err = svc.ForwardAsChatCompletions(ctx, c, account, body, "", model)
						readPath = "usage.prompt_tokens_details.cached_tokens"
					}
					require.NoError(t, err)
					cacheKey := gjson.GetBytes(upstream.lastBody, "prompt_cache_key").String()
					require.NotEmpty(t, cacheKey)
					if firstKey == "" {
						firstKey = cacheKey
					}
					require.Equal(t, firstKey, cacheKey)
					require.Equal(t, tc.read, result.Usage.CacheReadInputTokens)
					var clientRead int
					for _, line := range strings.Split(rec.Body.String(), "\n") {
						if payload, ok := strings.CutPrefix(line, "data:"); ok {
							clientRead = max(clientRead, int(gjson.Get(payload, readPath).Int()))
						}
					}
					require.Equal(t, tc.read, clientRead)
					require.NoError(t, svc.RecordUsage(ctx, &OpenAIRecordUsageInput{
						Result: result, APIKey: key, User: &User{ID: 1}, Account: account,
					}))
					log := repo.lastLog
					require.NotNil(t, log)
					require.Equal(t, tc.read, log.CacheReadTokens)
					require.Equal(t, tc.write, log.CacheCreationTokens)
					require.Equal(t, 10000-tc.read-tc.write, log.InputTokens)
					if tc.read == 0 {
						require.Zero(t, log.CacheReadCost)
						require.Nil(t, log.CacheReadAdjustment)
					}
				})
			}
		})
	}
}

func TestOpenAIPromptCacheFallbackRejectedByGateway(t *testing.T) {
	for _, path := range []string{"/v1/responses", "/v1/chat/completions", "/v1/messages"} {
		t.Run(path, func(t *testing.T) {
			account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey, Concurrency: 1,
				Credentials: map[string]any{"api_key": "test"}, Extra: map[string]any{"openai_responses_supported": true}}
			upstream := &httpUpstreamRecorder{responses: []*http.Response{
				{StatusCode: 400, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"error":{"message":"Unsupported parameter: prompt_cache_key","code":"unsupported_parameter"}}`))},
				openAICompatSSECompletedResponse("resp_1", "gpt-6.3-astra"),
			}}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, path, nil)
			body := []byte(`{"model":"gpt-6.3-astra","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
			var err error
			switch path {
			case "/v1/responses":
				_, err = svc.Forward(context.Background(), c, account, []byte(`{"model":"gpt-6.3-astra","stream":true,"input":"hello"}`))
			case "/v1/messages":
				_, err = svc.ForwardAsAnthropic(context.Background(), c, account, body, "", "gpt-6.3-astra")
			default:
				_, err = svc.ForwardAsChatCompletions(context.Background(), c, account, body, "", "gpt-6.3-astra")
			}
			require.NoError(t, err)
			require.Len(t, upstream.bodies, 2)
			require.NotEmpty(t, gjson.GetBytes(upstream.bodies[0], "prompt_cache_key").String())
			require.False(t, gjson.GetBytes(upstream.bodies[1], "prompt_cache_key").Exists())
			require.Empty(t, upstream.requests[1].Header.Get("session_id"))
			require.JSONEq(t, gjson.GetBytes(upstream.bodies[0], "input").Raw, gjson.GetBytes(upstream.bodies[1], "input").Raw)
		})
	}
}

func TestResponsesPromptCacheFallbackBoundaries(t *testing.T) {
	account := &Account{ID: 1, Platform: PlatformOpenAI, Type: AccountTypeAPIKey,
		Credentials: map[string]any{"api_key": "test"}, Extra: map[string]any{"openai_responses_supported": true}}
	ctx := context.Background()
	require.False(t, canDeriveOpenAIPromptCacheKey(ctx, account, "gpt-image-2", "gpt-6.3-astra"))
	require.False(t, canDeriveOpenAIPromptCacheKey(ctx, account, "custom-alias", "gpt-image-2"))
	for _, tc := range []struct{ name, fields, expected string }{
		{"client key", `"input":"hello","prompt_cache_key":"original-client-key"`, "original-client-key"},
		{"continuation", `"input":"next","previous_response_id":"resp_123"`, ""},
		{"conversation", `"input":"next","conversation":"conv_123"`, ""},
		{"no user", `"input":[{"role":"developer","content":"system prompt"}]`, ""},
		{"empty user", `"input":[{"role":"user","content":"  "}]`, ""},
		{"image tool", `"input":"draw","tool_choice":{"type":"image_generation"}`, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
			upstream := &httpUpstreamRecorder{resp: openAICompatSSECompletedResponse("resp_1", "gpt-6.3-astra")}
			svc := &OpenAIGatewayService{cfg: &config.Config{}, httpUpstream: upstream}
			body := []byte(`{"model":"gpt-6.3-astra","stream":true,` + tc.fields + `}`)
			_, err := svc.Forward(ctx, c, account, body)
			require.NoError(t, err)
			require.Equal(t, tc.expected, gjson.GetBytes(upstream.lastBody, "prompt_cache_key").String())
			require.Empty(t, upstream.lastReq.Header.Get("session_id"))
		})
	}
}

func TestResponsesPromptCacheFallbackUsesConversationPrefix(t *testing.T) {
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	key := func(body string) string { return deriveResponsesPromptCacheKey(c, []byte(body), "gpt-6.3-astra") }
	first := key(`{"input":[{"role":"user","content":"start here"}]}`)
	require.NotEmpty(t, first)
	require.Equal(t, first, key(`{"input":[{"role":"user","content":"start here"},{"role":"developer","content":"reminder"},{"role":"user","content":"next"}]}`))
	require.NotEqual(t, first, key(`{"input":[{"role":"user","content":"other"}]}`))
	c.Request.Header.Set("X-Session-Id", "stable-session")
	require.Equal(t, key(`{"input":"initial"}`), key(`{"input":"after compaction"}`))
	require.NotEqual(t, first, key(`{"input":[{"role":"user","content":"start here"}]}`))
}

func TestSupportsOpenAICompatMessagesReplay_GPT6AstraForms(t *testing.T) {
	for _, model := range []string{
		"gpt-6",
		"gpt-6-astra",
		"openai/gpt-6",
		"openai/gpt-6-astra",
		"OPENAI/GPT-6_ASTRA",
		"provider/gpt-6-astra",
	} {
		require.True(t, supportsOpenAICompatMessagesReplay(model), model)
	}

	for _, model := range []string{
		"gpt-6-terra",
		"gpt-6.1",
		"gpt-6-astra-preview",
		"gpt-6-astra-unrelated-name",
		"gpt-6-astra-2026-09-01",
		"gpt-6-astra-2026-09-01-extra",
		"gpt-6-astra-v",
		"gpt-6-astra-v1.beta",
		"claude-sonnet-4-5",
		"gpt-4o",
	} {
		require.False(t, supportsOpenAICompatMessagesReplay(model), model)
	}
}

func TestDeriveCompatPromptCacheKey_StableAcrossLaterTurns(t *testing.T) {
	base := &apicompat.ChatCompletionsRequest{
		Model: "gpt-5.4",
		Messages: []apicompat.ChatMessage{
			{Role: "system", Content: mustRawJSON(t, `"You are helpful."`)},
			{Role: "user", Content: mustRawJSON(t, `"Hello"`)},
		},
	}
	extended := &apicompat.ChatCompletionsRequest{
		Model: "gpt-5.4",
		Messages: []apicompat.ChatMessage{
			{Role: "system", Content: mustRawJSON(t, `"You are helpful."`)},
			{Role: "user", Content: mustRawJSON(t, `"Hello"`)},
			{Role: "assistant", Content: mustRawJSON(t, `"Hi there!"`)},
			{Role: "user", Content: mustRawJSON(t, `"How are you?"`)},
		},
	}

	k1 := deriveCompatPromptCacheKey(base, "gpt-5.4")
	k2 := deriveCompatPromptCacheKey(extended, "gpt-5.4")
	require.Equal(t, k1, k2, "cache key should be stable across later turns")
	require.NotEmpty(t, k1)
}

func TestDeriveCompatPromptCacheKey_DiffersAcrossSessions(t *testing.T) {
	req1 := &apicompat.ChatCompletionsRequest{
		Model: "gpt-5.4",
		Messages: []apicompat.ChatMessage{
			{Role: "user", Content: mustRawJSON(t, `"Question A"`)},
		},
	}
	req2 := &apicompat.ChatCompletionsRequest{
		Model: "gpt-5.4",
		Messages: []apicompat.ChatMessage{
			{Role: "user", Content: mustRawJSON(t, `"Question B"`)},
		},
	}

	k1 := deriveCompatPromptCacheKey(req1, "gpt-5.4")
	k2 := deriveCompatPromptCacheKey(req2, "gpt-5.4")
	require.NotEqual(t, k1, k2, "different first user messages should yield different keys")
}

func TestDeriveCompatPromptCacheKey_UsesResolvedSparkFamily(t *testing.T) {
	req := &apicompat.ChatCompletionsRequest{
		Model: "gpt-5.3-codex-spark",
		Messages: []apicompat.ChatMessage{
			{Role: "user", Content: mustRawJSON(t, `"Question A"`)},
		},
	}

	k1 := deriveCompatPromptCacheKey(req, "gpt-5.3-codex-spark")
	k2 := deriveCompatPromptCacheKey(req, " openai/gpt-5.3-codex-spark ")
	require.NotEmpty(t, k1)
	require.Equal(t, k1, k2, "resolved spark family should derive a stable compat cache key")
}

func TestDeriveAnthropicCompatPromptCacheKey_StableAcrossLaterTurns(t *testing.T) {
	base := &apicompat.AnthropicRequest{
		Model:  "claude-sonnet-4-5",
		System: mustRawJSON(t, `"You are helpful."`),
		Messages: []apicompat.AnthropicMessage{
			{Role: "user", Content: mustRawJSON(t, `"Open repo"`)},
		},
	}
	extended := &apicompat.AnthropicRequest{
		Model:  "claude-sonnet-4-5",
		System: mustRawJSON(t, `"You are helpful."`),
		Messages: []apicompat.AnthropicMessage{
			{Role: "user", Content: mustRawJSON(t, `"Open repo"`)},
			{Role: "assistant", Content: mustRawJSON(t, `"Opened."`)},
			{Role: "user", Content: mustRawJSON(t, `"Run tests"`)},
		},
	}

	k1 := deriveAnthropicCompatPromptCacheKey(base, "gpt-5.3-codex")
	k2 := deriveAnthropicCompatPromptCacheKey(extended, "gpt-5.3-codex")
	require.NotEmpty(t, k1)
	require.Equal(t, k1, k2, "cache key should stay stable as later Claude Code turns append history")
}

func TestDeriveAnthropicCompatPromptCacheKey_UsesCacheControlAnchors(t *testing.T) {
	base := &apicompat.AnthropicRequest{
		Model: "claude-sonnet-4-5",
		System: mustRawJSON(t, `[
			{"type":"text","text":"project instructions","cache_control":{"type":"ephemeral"}}
		]`),
		Messages: []apicompat.AnthropicMessage{
			{Role: "user", Content: mustRawJSON(t, `[
				{"type":"text","text":"repo anchor","cache_control":{"type":"ephemeral"}}
			]`)},
		},
	}
	extended := &apicompat.AnthropicRequest{
		Model:  base.Model,
		System: base.System,
		Messages: []apicompat.AnthropicMessage{
			base.Messages[0],
			{Role: "assistant", Content: mustRawJSON(t, `[{"type":"text","text":"Opened."}]`)},
			{Role: "user", Content: mustRawJSON(t, `[{"type":"text","text":"Run tests"}]`)},
		},
	}

	k1 := deriveAnthropicCompatPromptCacheKey(base, "gpt-5.4")
	k2 := deriveAnthropicCompatPromptCacheKey(extended, "gpt-5.4")
	require.NotEmpty(t, k1)
	require.Equal(t, k1, k2)
	require.True(t, strings.HasPrefix(k1, "anthropic-cache-"))
	require.False(t, strings.HasPrefix(k1, compatPromptCacheKeyPrefix))
}
