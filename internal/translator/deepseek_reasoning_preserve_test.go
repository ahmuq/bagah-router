package translator

import (
	json "encoding/json/v2"
	"strings"
	"testing"
)

// TestGeminiThoughtMapsToReasoningContent checks that a Gemini model turn with
// thought parts becomes an OpenAI assistant message carrying reasoning_content
// rather than dropping the thoughts.
func TestGeminiThoughtMapsToReasoningContent(t *testing.T) {
	cases := []struct {
		name   string
		parts  string
		wantRC string
	}{
		{
			name:   "single thought part",
			parts:  `[{"text":"I need to check the weather","thought":true}]`,
			wantRC: "I need to check the weather",
		},
		{
			name:   "multiple thought parts join with newline",
			parts:  `[{"text":"step one","thought":true},{"text":"step two","thought":true}]`,
			wantRC: "step one\nstep two",
		},
		{
			name:   "thought alongside plain text",
			parts:  `[{"text":"I am thinking","thought":true},{"text":"final answer"}]`,
			wantRC: "I am thinking",
		},
		{
			name:   "thought with empty text contributes nothing",
			parts:  `[{"text":"","thought":true}]`,
			wantRC: "",
		},
	}

	for _, tt := range cases {
		t.Run(tt.name, func(t *testing.T) {
			body := []byte(`{"contents":[{"role":"model","parts":` + tt.parts + `}]}`)
			out, err := GeminiClientToChatRequest(body, "m", false)
			if err != nil {
				t.Fatalf("convert: %v", err)
			}
			var chat map[string]any
			if err := json.Unmarshal(out, &chat); err != nil {
				t.Fatalf("parse: %v", err)
			}
			msgs, _ := chat["messages"].([]any)
			if len(msgs) == 0 {
				t.Fatal("no messages produced")
			}
			msg := msgs[0].(map[string]any)
			if role, _ := msg["role"].(string); role != "assistant" {
				t.Errorf("model turn became role %v, want assistant", role)
			}
			got, _ := msg["reasoning_content"].(string)
			if got != tt.wantRC {
				t.Errorf("reasoning_content = %q, want %q", got, tt.wantRC)
			}
			if tt.wantRC == "" && strings.Contains(string(out), "reasoning_content") {
				t.Error("reasoning_content should not be present for empty thought")
			}
		})
	}
}
