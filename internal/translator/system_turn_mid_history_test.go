package translator

import (
	json "encoding/json/v2"
	"strings"
	"testing"
)

func TestSanitizeClaudePassthrough_MidHistorySystemTurnCaching(t *testing.T) {
	tests := []struct {
		name           string
		input          string
		wantSystem     string
		wantRoles      []string
		checkUserTurn  func(t *testing.T, msgs []any)
		checkLastSysFn func(t *testing.T, req map[string]any)
	}{
		{
			name: "folds mid-history system turn into previous user turn after tool_result",
			input: `{"model":"claude-sonnet-4-6","max_tokens":16,"system":"base rules","messages":[
				{"role":"user","content":"one"},
				{"role":"assistant","content":[{"type":"tool_use","id":"t1","name":"Bash","input":{"command":"ls"}}]},
				{"role":"user","content":[{"type":"tool_result","tool_use_id":"t1","content":"ok"}]},
				{"role":"system","content":"tool completed"}
			]}`,
			wantSystem: "base rules",
			wantRoles:  []string{"user", "assistant", "user"},
			checkUserTurn: func(t *testing.T, msgs []any) {
				t.Helper()
				userMsg, _ := msgs[2].(map[string]any)
				blocks, _ := userMsg["content"].([]any)
				if len(blocks) != 2 {
					t.Fatalf("expected 2 content blocks, got %#v", userMsg["content"])
				}
				first, _ := blocks[0].(map[string]any)
				second, _ := blocks[1].(map[string]any)
				if first["type"] != "tool_result" {
					t.Errorf("first block type = %v, want tool_result", first["type"])
				}
				text, _ := second["text"].(string)
				if !strings.Contains(text, "<system-reminder>") || !strings.Contains(text, "tool completed") {
					t.Errorf("expected wrapped system-reminder in second block, got %q", text)
				}
			},
		},
		{
			name: "preserves bare-object user content when lifting mid-history system turn",
			input: `{"model":"claude-sonnet-4-6","max_tokens":16,"system":"base rules","messages":[
				{"role":"user","content":"one"},
				{"role":"assistant","content":"two"},
				{"role":"user","content":{"type":"text","text":"bare block"}},
				{"role":"system","content":"trailing note"}
			]}`,
			wantSystem: "base rules",
			wantRoles:  []string{"user", "assistant", "user"},
			checkUserTurn: func(t *testing.T, msgs []any) {
				t.Helper()
				userMsg, _ := msgs[2].(map[string]any)
				blocks, _ := userMsg["content"].([]any)
				if len(blocks) != 2 {
					t.Fatalf("expected bare-object + reminder blocks, got %#v", userMsg["content"])
				}
				first, _ := blocks[0].(map[string]any)
				second, _ := blocks[1].(map[string]any)
				if first["text"] != "bare block" {
					t.Errorf("bare object text = %v, want bare block", first["text"])
				}
				if text, _ := second["text"].(string); !strings.Contains(text, "trailing note") {
					t.Errorf("second block text = %q, want trailing note", text)
				}
			},
		},
		{
			name: "falls back to top-level system field when no neighbouring user turn exists",
			input: `{"model":"claude-sonnet-4-6","max_tokens":16,"system":"base rules","messages":[
				{"role":"assistant","content":"hello"},
				{"role":"system","content":"orphan reminder"},
				{"role":"assistant","content":"next"}
			]}`,
			wantRoles: []string{"assistant", "assistant"},
			checkLastSysFn: func(t *testing.T, req map[string]any) {
				t.Helper()
				sys, _ := req["system"].(string)
				if !strings.Contains(sys, "base rules") || !strings.Contains(sys, "orphan reminder") {
					t.Errorf("expected base rules + orphan reminder in top-level system, got %q", sys)
				}
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := SanitizeClaudePassthrough([]byte(tt.input), true)
			var req map[string]any
			if err := json.Unmarshal(out, &req); err != nil {
				t.Fatalf("unmarshal sanitized request: %v", err)
			}
			msgs, _ := req["messages"].([]any)
			var gotRoles []string
			for _, raw := range msgs {
				if m, ok := raw.(map[string]any); ok {
					r, _ := m["role"].(string)
					gotRoles = append(gotRoles, r)
				}
			}
			if len(gotRoles) != len(tt.wantRoles) {
				t.Fatalf("roles = %v, want %v", gotRoles, tt.wantRoles)
			}
			for i := range tt.wantRoles {
				if gotRoles[i] != tt.wantRoles[i] {
					t.Errorf("role[%d] = %q, want %q", i, gotRoles[i], tt.wantRoles[i])
				}
			}
			if tt.wantSystem != "" {
				if sys, _ := req["system"].(string); sys != tt.wantSystem {
					t.Errorf("system = %q, want %q", sys, tt.wantSystem)
				}
			}
			if tt.checkUserTurn != nil {
				tt.checkUserTurn(t, msgs)
			}
			if tt.checkLastSysFn != nil {
				tt.checkLastSysFn(t, req)
			}
		})
	}
}
