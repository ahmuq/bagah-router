package chat

import "testing"

// claudeNativeMember decides whether a combo member's reply may pass through
// untranslated. Getting it wrong is visible: translating an already-Claude SSE
// stream yields zero chunks, and the turn fails over with an empty body.
func TestClaudeNativeMember(t *testing.T) {
	h := &ChatHandler{}
	tests := []struct {
		provider string
		want     bool
	}{
		{"claude", true},
		{"anthropic", true},
		// A custom node has no registry entry, so the prefix is the only signal
		// that its endpoint speaks Messages. This is the case the upstream test
		// stages, and the one a registry-only check misses.
		{"anthropic-compatible-acme", true},
		{"deepseek", false},
		{"openai", false},
	}
	for _, tt := range tests {
		t.Run(tt.provider, func(t *testing.T) {
			if got := h.claudeNativeMember(tt.provider); got != tt.want {
				t.Errorf("claudeNativeMember(%q) = %v, want %v", tt.provider, got, tt.want)
			}
		})
	}
}
