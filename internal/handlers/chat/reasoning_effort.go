package chat

import (
	"strings"

	json "9router/proxy/internal/fastjson"
	"9router/proxy/internal/payloadcapture"
)

// Reasoning effort extraction mirrors Cartethyia's canonical efforts tuple:
// none, minimal, low, medium, high, xhigh, max. Each client dialect names the
// knob differently, so every shape this gateway accepts is read here and
// normalized to one of those words (or the raw budget, for a Claude thinking
// budget that outgrew the named ladder).
//
// The value is what the CLIENT asked for — the provider may answer with its
// own idea of effort, and nothing here assumes the two agree.

// effortFromTokens maps a Claude-style thinking budget onto the named ladder.
// The thresholds are the ones the ladder implies rather than a provider
// contract: no upstream publishes budget→level boundaries, so this mapping is
// fixed in the payloadcapture vocabulary where it is written and read, never
// guessed twice.
func effortFromTokens(budget int) string {
	return payloadcapture.EffortFromTokens(budget)
}

func normalizeEffort(v any) string {
	s, ok := v.(string)
	if !ok || s == "" {
		return ""
	}
	s = strings.ToLower(strings.TrimSpace(s))
	switch s {
	case "none", "minimal", "low", "medium", "high", "xhigh", "max":
		return s
	case "auto":
		// Some clients send "auto" — the provider decides. Recorded verbatim
		// instead of folded to empty, because "the client deferred the
		// decision" is a different fact from "no effort was requested".
		return "auto"
	default:
		// A dialect that names something outside the ladder still has its
		// own word shown; a wrong level guess would be less honest.
		return s
	}
}

// reasoningEffortFromRequest reads the effort knob from a request body of any
// dialect this gateway serves:
//   - OpenAI Chat Completions / Responses: reasoning_effort, reasoning.effort
//   - Anthropic Messages: thinking.budget_tokens, thinking.type
//   - Gemini: generationConfig.thinkingConfig.thinkingBudget / thinkingLevel
func reasoningEffortFromRequest(body []byte) string {
	if len(body) == 0 {
		return ""
	}
	var raw map[string]any
	if err := json.Unmarshal(body, &raw); err != nil {
		return ""
	}

	if e := normalizeEffort(raw["reasoning_effort"]); e != "" {
		return e
	}
	if reasoning, ok := raw["reasoning"].(map[string]any); ok {
		if e := normalizeEffort(reasoning["effort"]); e != "" {
			return e
		}
	}
	if thinking, ok := raw["thinking"].(map[string]any); ok {
		if t, _ := thinking["type"].(string); t == "disabled" {
			return "none"
		}
		if budget, ok := thinking["budget_tokens"].(float64); ok {
			return effortFromTokens(int(budget))
		}
	}
	if genCfg, ok := raw["generationConfig"].(map[string]any); ok {
		if thinkingCfg, ok := genCfg["thinkingConfig"].(map[string]any); ok {
			if lvl := normalizeEffort(thinkingCfg["thinkingLevel"]); lvl != "" {
				return lvl
			}
			if budget, ok := thinkingCfg["thinkingBudget"].(float64); ok {
				return effortFromTokens(int(budget))
			}
		}
	}
	return ""
}
