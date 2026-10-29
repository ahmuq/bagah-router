package chat

import (
	"context"
	"errors"
	"testing"
)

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

// TestClassifyFailure pins the drawer banner's vocabulary: the layer names the
// thing to investigate, so a client abort must not read as a gateway fault.
func TestClassifyFailure(t *testing.T) {
	tests := []struct {
		name  string
		err   error
		code  int
		kind  string
		layer string
	}{
		{"client abort status", context.Canceled, 499, "client_aborted", "client"},
		{"upstream forbidden", &upstreamError{StatusCode: 403}, 502, "permission_denied", "upstream"},
		{"upstream rate limited", &upstreamError{StatusCode: 429}, 502, "rate_limited", "upstream"},
		{"upstream generic", &upstreamError{StatusCode: 500}, 502, "upstream_http", "upstream"},
		{"gateway 502", errors.New("parse failed"), 502, "gateway_error", "gateway"},
		{"rate limited", errors.New("429"), 429, "rate_limited", "upstream"},
		{"permission", errors.New("403"), 403, "permission_denied", "gateway"},
		{"generic", errors.New("boom"), 500, "request_failed", "gateway"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			kind, layer := classifyFailure(tt.err, tt.code)
			if kind != tt.kind || layer != tt.layer {
				t.Fatalf("classifyFailure = (%s, %s), want (%s, %s)", kind, layer, tt.kind, tt.layer)
			}
		})
	}
}
