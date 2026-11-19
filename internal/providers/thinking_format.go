package providers

import "strings"

// ThinkingFormatFor reports the wire dialect a provider expects for reasoning
// fields ("" = the model's own capability decides). It mirrors the upstream
// registry's transport.thinkingFormat and is consumed by the thinking package
// when a model carries no capability row of its own — the common case on an
// OpenAI-compatible gateway, whose models are declared nowhere.
func ThinkingFormatFor(provider string) string {
	if cfg, ok := KnownProviders[provider]; ok {
		return cfg.ThinkingFormat
	}
	return ""
}

// PreservesCacheControl reports whether a provider keeps the cache_control
// markers on its content blocks (upstream's quirks.preserveCacheControl). The
// OpenAI format filter strips them everywhere else, because a provider that
// does not implement them answers 400 on the unknown field.
func PreservesCacheControl(provider string) bool {
	if cfg, ok := KnownProviders[provider]; ok {
		return cfg.PreserveCacheControl
	}
	return false
}

// StrictReasoningRemoving reports whether a provider rejects unknown
// assistant-message reasoning fields echoed on history (upstream
// paramSupport dropMessageFields): groq, mistral and cerebras answer 400 or 422
// on reasoning_content / reasoning / reasoning_details replayed by a reasoning
// client, which knocks them out of every multi-turn combo.
func StrictReasoningRemoving(provider string) bool {
	switch provider {
	case "groq", "mistral", "cerebras":
		return true
	}
	return false
}

// modelStripLists ports the `strip:[…]` declarations in the provider registry —
// the only two that exist. A model that cannot accept a content type gets those
// parts removed before translation instead of forwarded to a 400.
var modelStripLists = map[string]map[string][]string{
	"kiro": {
		"deepseek-3.2":     {"image", "audio"},
		"qwen3-coder-next": {"image", "audio"},
	},
}

// ModelStrip returns the content types to strip from messages for a model, or
// nil when the model accepts everything. A vendor prefix ("zai-org/…") is cut
// before lookup; the caller passes the alias-resolved provider.
func ModelStrip(provider, model string) []string {
	lists, ok := modelStripLists[provider]
	if !ok {
		return nil
	}
	bare := model
	if i := strings.LastIndexByte(model, '/'); i >= 0 {
		bare = model[i+1:]
	}
	return lists[bare]
}
