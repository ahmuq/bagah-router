package providers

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
