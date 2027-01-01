package service

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	"github.com/Wei-Shaw/sub2api/internal/pkg/apicompat"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const compatPromptCacheKeyPrefix = "compat_cc_"

func shouldAutoInjectPromptCacheKeyForCompat(model string) bool {
	name := strings.ReplaceAll(strings.ToLower(lastOpenAIModelSegment(model)), "_", "-")
	return name != "" && !isOpenAIImageBillingModelAlias(name) &&
		!strings.HasPrefix(name, "dall-e") && !strings.HasPrefix(name, "dalle") &&
		!strings.HasPrefix(name, "flux") && !strings.HasPrefix(name, "nano-banana")
}

type skipGeneratedPromptCacheKey struct{}

// Only the OpenAI Responses protocol supports this fallback here. Check both
// ends of a mapping: image-only requests can be rewritten to a text model.
func canDeriveOpenAIPromptCacheKey(ctx context.Context, account *Account, requested, upstream string) bool {
	return ctx.Value(skipGeneratedPromptCacheKey{}) == nil &&
		account != nil && (account.IsOpenAIOAuthLike() || account.IsOpenAIApiKey()) &&
		shouldAutoInjectPromptCacheKeyForCompat(requested) && shouldAutoInjectPromptCacheKeyForCompat(upstream)
}

// Some third-party Responses gateways reject optional OpenAI parameters.
// Retry only for an explicit field rejection, never for an arbitrary 400.
func rejectsGeneratedPromptCacheKey(status int, response []byte) bool {
	if status != http.StatusBadRequest {
		return false
	}
	message := strings.ToLower(extractUpstreamErrorMessage(response))
	if !isExplicitOpenAIResponsesFieldRejection(strings.ToLower(extractUpstreamErrorCode(response)), message) {
		return false
	}
	param := openAIJSONString(gjson.GetBytes(response, "error.param"))
	messageParam := openAIResponsesRejectedParamFromMessage(message)
	if param == "" {
		return messageParam == "prompt_cache_key"
	}
	return param == "prompt_cache_key" && (messageParam == "" || messageParam == param)
}

// Native Responses and Responses-shaped Chat clients often omit a cache key.
// An explicit session survives history truncation. Without one, require an
// actual user turn; a model name alone must never join unrelated conversations.
func deriveResponsesPromptCacheKey(c *gin.Context, body []byte, upstream string) string {
	root := parseRawJSONView(body)
	if root.Get("previous_response_id").String() != "" || root.Get("conversation").String() != "" {
		return ""
	}
	seed := explicitOpenAIHeaderSessionID(c)
	if seed == "" {
		seed = openAIJSONString(root.Get("client_metadata.session_id"))
	}
	if seed != "" {
		return "compat_session_" + hashSensitiveValueForLog(upstream+"|"+seed)
	}
	seed = deriveOpenAIAnchoredContentSessionSeed(body)
	if seed == "" {
		return ""
	}
	return "compat_resp_" + hashSensitiveValueForLog(upstream+"|"+seed)
}

// Automatic prompt routing must not enable history trimming, tool instructions
// or previous_response_id on additional Messages models.
func supportsOpenAICompatMessagesReplay(model string) bool {
	trimmed := strings.TrimSpace(strings.ToLower(model))
	canonical := canonicalizeOpenAIModelAliasSpelling(trimmed)
	// GPT-6 is the public alias for Astra. Keep this deliberately scoped to
	// Astra so other GPT-6 families do not inherit Messages compatibility state.
	if canonical == "gpt-6" || canonical == "gpt-6-astra" {
		return true
	}
	// 仅对原有兼容模型启用历史重放逻辑，避免 normalizeCodexModel
	// 的默认兜底把任意模型（如 gpt-4o、claude-*）误判为 gpt-5.4。
	if !strings.Contains(trimmed, "gpt-5") && !strings.Contains(trimmed, "codex") {
		return false
	}
	normalized := strings.TrimSpace(strings.ToLower(normalizeCodexModel(trimmed)))
	return strings.HasPrefix(normalized, "gpt-5") || strings.Contains(normalized, "codex")
}

func deriveCompatPromptCacheKey(req *apicompat.ChatCompletionsRequest, mappedModel string) string {
	if req == nil {
		return ""
	}

	normalizedModel := normalizeCodexModel(strings.TrimSpace(mappedModel))
	if normalizedModel == "" {
		normalizedModel = normalizeCodexModel(strings.TrimSpace(req.Model))
	}
	if normalizedModel == "" {
		normalizedModel = strings.TrimSpace(req.Model)
	}

	seedParts := []string{"model=" + normalizedModel}
	if req.ReasoningEffort != "" {
		seedParts = append(seedParts, "reasoning_effort="+strings.TrimSpace(req.ReasoningEffort))
	}
	if len(req.ToolChoice) > 0 {
		seedParts = append(seedParts, "tool_choice="+normalizeCompatSeedJSON(req.ToolChoice))
	}
	if len(req.Tools) > 0 {
		if raw, err := json.Marshal(req.Tools); err == nil {
			seedParts = append(seedParts, "tools="+normalizeCompatSeedJSON(raw))
		}
	}
	if len(req.Functions) > 0 {
		if raw, err := json.Marshal(req.Functions); err == nil {
			seedParts = append(seedParts, "functions="+normalizeCompatSeedJSON(raw))
		}
	}

	for _, msg := range req.Messages {
		switch strings.TrimSpace(msg.Role) {
		case "system", "developer":
			seedParts = append(seedParts, strings.TrimSpace(msg.Role)+"="+normalizeCompatSeedJSON(msg.Content))
		case "user":
			if !hasMeaningfulOpenAIContent(parseRawJSONView(msg.Content)) {
				return ""
			}
			seedParts = append(seedParts, "first_user="+normalizeCompatSeedJSON(msg.Content))
			return compatPromptCacheKeyPrefix + hashSensitiveValueForLog(strings.Join(seedParts, "|"))
		}
	}
	return ""
}

func deriveAnthropicCompatPromptCacheKey(req *apicompat.AnthropicRequest, mappedModel string) string {
	if req == nil {
		return ""
	}
	if anchorKey := deriveAnthropicCacheControlPromptCacheKey(req); anchorKey != "" {
		return anchorKey
	}

	normalizedModel := normalizeCodexModel(strings.TrimSpace(mappedModel))
	if normalizedModel == "" {
		normalizedModel = normalizeCodexModel(strings.TrimSpace(req.Model))
	}
	if normalizedModel == "" {
		normalizedModel = strings.TrimSpace(req.Model)
	}

	seedParts := []string{"model=" + normalizedModel}
	if req.OutputConfig != nil && strings.TrimSpace(req.OutputConfig.Effort) != "" {
		seedParts = append(seedParts, "effort="+strings.TrimSpace(req.OutputConfig.Effort))
	}
	if len(req.ToolChoice) > 0 {
		seedParts = append(seedParts, "tool_choice="+normalizeCompatSeedJSON(req.ToolChoice))
	}
	if len(req.Tools) > 0 {
		if raw, err := json.Marshal(req.Tools); err == nil {
			seedParts = append(seedParts, "tools="+normalizeCompatSeedJSON(raw))
		}
	}
	if len(req.System) > 0 {
		seedParts = append(seedParts, "system="+normalizeCompatSeedJSON(req.System))
	}

	firstUserCaptured := false
	for _, msg := range req.Messages {
		if strings.TrimSpace(msg.Role) != "user" || firstUserCaptured {
			continue
		}
		seedParts = append(seedParts, "first_user="+normalizeCompatSeedJSON(msg.Content))
		firstUserCaptured = true
	}

	return compatPromptCacheKeyPrefix + hashSensitiveValueForLog(strings.Join(seedParts, "|"))
}

func deriveAnthropicCacheControlPromptCacheKey(req *apicompat.AnthropicRequest) string {
	if req == nil {
		return ""
	}

	var parts []string
	var systemBlocks []apicompat.AnthropicContentBlock
	if len(req.System) > 0 && json.Unmarshal(req.System, &systemBlocks) == nil {
		for _, block := range systemBlocks {
			if block.Type == "text" &&
				block.CacheControl != nil &&
				strings.TrimSpace(block.CacheControl.Type) == "ephemeral" &&
				strings.TrimSpace(block.Text) != "" {
				parts = append(parts, "system:"+strings.TrimSpace(block.Text))
			}
		}
	}

	firstUserAnchor := ""
	for _, msg := range req.Messages {
		var blocks []apicompat.AnthropicContentBlock
		if len(msg.Content) == 0 || json.Unmarshal(msg.Content, &blocks) != nil {
			continue
		}
		role := strings.TrimSpace(msg.Role)
		for _, block := range blocks {
			if block.Type != "text" ||
				block.CacheControl == nil ||
				strings.TrimSpace(block.CacheControl.Type) != "ephemeral" ||
				strings.TrimSpace(block.Text) == "" {
				continue
			}
			switch role {
			case "user":
				if firstUserAnchor == "" {
					firstUserAnchor = strings.TrimSpace(block.Text)
				}
			case "assistant":
				parts = append(parts, "assistant:"+strings.TrimSpace(block.Text))
			}
		}
	}
	if firstUserAnchor != "" {
		parts = append(parts, "user_anchor:"+firstUserAnchor)
	}
	if len(parts) == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte("anthropic-cache:" + strings.Join(parts, "\n")))
	return fmt.Sprintf("anthropic-cache-%x", sum[:16])
}

func normalizeCompatSeedJSON(v json.RawMessage) string {
	if len(v) == 0 {
		return ""
	}
	var tmp any
	if err := json.Unmarshal(v, &tmp); err != nil {
		return string(v)
	}
	out, err := json.Marshal(tmp)
	if err != nil {
		return string(v)
	}
	return string(out)
}
