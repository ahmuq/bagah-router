package payloadcapture

// EffortFromTokens maps a Claude-style thinking budget onto the named ladder
// (none, low, medium, high, max). The thresholds are the ones the ladder
// implies rather than a provider contract: no upstream publishes budget→level
// boundaries, so the mapping lives here where the effort vocabulary is
// defined — written once, read by every drawer that shows the thinking chip.
func EffortFromTokens(budget int) string {
	switch {
	case budget <= 0:
		return "none"
	case budget <= 2048:
		return "low"
	case budget <= 8192:
		return "medium"
	case budget <= 32768:
		return "high"
	default:
		return "max"
	}
}
