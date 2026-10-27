package chat

import "testing"

// TestReasoningEffortFromRequest pins the dialect map the usage table's
// thinking chip depends on: every client shape the gateway accepts is read
// here, unknown coined levels pass through verbatim, and a body that asks for
// nothing answers empty (not "none" — "not requested" and "explicitly
// disabled" are different facts on a row).
func TestReasoningEffortFromRequest(t *testing.T) {
	tests := []struct {
		name string
		body string
		want string
	}{
		{"openai reasoning_effort", `{"model":"m","reasoning_effort":"high"}`, "high"},
		{"openai uppercase normalizes", `{"reasoning_effort":"HIGH"}`, "high"},
		{"responses reasoning.effort", `{"reasoning":{"effort":"xhigh"}}`, "xhigh"},
		{"auto is kept verbatim", `{"reasoning_effort":"auto"}`, "auto"},
		{"claude disabled", `{"thinking":{"type":"disabled"}}`, "none"},
		{"claude tiny budget", `{"thinking":{"budget_tokens":1024}}`, "low"},
		{"claude medium budget", `{"thinking":{"budget_tokens":8192}}`, "medium"},
		{"claude max budget", `{"thinking":{"budget_tokens":65536}}`, "max"},
		{"gemini level", `{"generationConfig":{"thinkingConfig":{"thinkingLevel":"high"}}}`, "high"},
		{"gemini budget", `{"generationConfig":{"thinkingConfig":{"thinkingBudget":4096}}}`, "medium"},
		{"gemini zero budget", `{"generationConfig":{"thinkingConfig":{"thinkingBudget":0}}}`, "none"},
		{"coined level passes through", `{"reasoning_effort":"turbo"}`, "turbo"},
		{"no knob", `{"messages":[]}`, ""},
		{"invalid json", `{`, ""},
		{"empty body", ``, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := reasoningEffortFromRequest([]byte(tt.body)); got != tt.want {
				t.Errorf("reasoningEffortFromRequest(%s) = %q, want %q", tt.body, got, tt.want)
			}
		})
	}
}
