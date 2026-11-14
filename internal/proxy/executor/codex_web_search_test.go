package executor

import (
	json "encoding/json/v2"
	"testing"
)

// buildCodexBody runs a client body through the Codex transform and hands back
// the forwarded Responses body, so a test asserts on what the backend receives.
func buildCodexBody(t *testing.T, body string) map[string]any {
	t.Helper()
	out, _, err := buildResponsesBody([]byte(body))
	if err != nil {
		t.Fatalf("buildResponsesBody: %v", err)
	}
	out, _, err = shapeCodexResponsesBody(out, false)
	if err != nil {
		t.Fatalf("shapeCodexResponsesBody: %v", err)
	}
	var req map[string]any
	if err := json.Unmarshal(out, &req); err != nil {
		t.Fatalf("decode %s: %v", out, err)
	}
	return req
}

// inputTypes lists the type of every input item, which is where the Lite
// prefix shows up.
func inputTypes(req map[string]any) []string {
	items, _ := req["input"].([]any)
	out := make([]string, 0, len(items))
	for _, item := range items {
		m, _ := item.(map[string]any)
		t, _ := m["type"].(string)
		out = append(out, t)
	}
	return out
}

func hasItemType(req map[string]any, want string) bool {
	for _, t := range inputTypes(req) {
		if t == want {
			return true
		}
	}
	return false
}

// toolList returns the forwarded top-level tools, or nil when the field is
// absent or not a list.
func toolList(req map[string]any) []any {
	items, _ := req["tools"].([]any)
	return items
}

// TestBuildResponsesBody_CodexLiteKeepsHostedWebSearch is upstream 7bf931781:
// Lite cannot execute a hosted search, so a body asking for one must stay on
// regular Responses instead of having the tool wrapped into the prefix and lost.
func TestBuildResponsesBody_CodexLiteKeepsHostedWebSearch(t *testing.T) {
	for _, model := range []string{"gpt-6-sol", "gpt-6-luna"} {
		t.Run(model, func(t *testing.T) {
			body := `{"model":"` + model + `","instructions":"be brief","tools":[{"type":"function","name":"run","parameters":{"type":"object","properties":{}}},{"type":"web_search"}],"tool_choice":"none","input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"search"}]}]}`
			req := buildCodexBody(t, body)

			if hasItemType(req, "additional_tools") {
				t.Errorf("hosted search must not travel in a Lite prefix: %v", inputTypes(req))
			}
			tools := toolList(req)
			if len(tools) != 2 {
				t.Fatalf("tools = %v, want both definitions on the top-level field", tools)
			}
			if got, _ := tools[1].(map[string]any)["type"].(string); got != "web_search" {
				t.Errorf("tools[1].type = %q, want web_search", got)
			}
			if got, _ := req["tool_choice"].(string); got != "none" {
				t.Errorf("tool_choice = %q, want the caller's choice to stand", got)
			}
			if got, _ := req["instructions"].(string); got != "be brief" {
				t.Errorf("instructions = %q, want them kept top-level off Lite", got)
			}
			if _, has := req["parallel_tool_calls"]; has {
				t.Error("parallel_tool_calls is a Lite-only field and must be absent")
			}
			if hasCodexLitePrefix(req) {
				t.Error("a body asking for hosted search must not claim the Lite transport")
			}
		})
	}
}

// TestBuildResponsesBody_CodexLiteLiftsHostedSearchOutOfPrefix: a body that
// already arrived in Lite shape carries the tool inside the prefix. It has to be
// lifted out, because that is the one place a search can no longer run.
func TestBuildResponsesBody_CodexLiteLiftsHostedSearchOutOfPrefix(t *testing.T) {
	body := `{"model":"gpt-6-sol","tools":null,"tool_choice":"none","input":[{"type":"additional_tools","role":"developer","tools":[{"type":"function","name":"run","parameters":{"type":"object","properties":{}}},{"type":"web_search"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"search"}]}]}`
	req := buildCodexBody(t, body)

	if hasItemType(req, "additional_tools") {
		t.Errorf("the prefix must be dropped: %v", inputTypes(req))
	}
	tools := toolList(req)
	if len(tools) != 2 {
		t.Fatalf("tools = %v, want the prefixed definitions lifted to the top level", tools)
	}
	if got, _ := tools[1].(map[string]any)["type"].(string); got != "web_search" {
		t.Errorf("tools[1].type = %q, want web_search", got)
	}
}

// TestBuildResponsesBody_CodexLiteKeepsDeveloperMessageWhenLifting: upstream
// drops the whole prefix but keeps the developer message that travelled beside
// it, because that message is the caller's own instructions. Losing it would
// answer the request under different instructions than the client asked for.
func TestBuildResponsesBody_CodexLiteKeepsDeveloperMessageWhenLifting(t *testing.T) {
	body := `{"model":"gpt-6-sol","instructions":"","tools":null,"input":[{"type":"additional_tools","role":"developer","tools":[{"type":"web_search"}]},{"type":"message","role":"developer","content":[{"type":"input_text","text":"Only answer in French"}]},{"type":"message","role":"user","content":[{"type":"input_text","text":"search"}]}]}`
	req := buildCodexBody(t, body)

	items, _ := req["input"].([]any)
	found := false
	for _, item := range items {
		m, _ := item.(map[string]any)
		if t, _ := m["type"].(string); t != "message" {
			continue
		}
		if text := ExtractSimpleText(mustMarshal(t, m["content"])); text == "Only answer in French" {
			found = true
		}
	}
	if !found {
		t.Errorf("the developer's own instructions were dropped with the prefix: %v", inputTypes(req))
	}
	if got, _ := req["instructions"].(string); got != "" {
		t.Errorf("instructions = %q, want empty (they already live in the input)", got)
	}
}

// TestBuildResponsesBody_CodexLiteDoesNotDuplicateTools: a replayed transcript
// can carry the same definition both top-level and inside the prefix, and a
// duplicate definition is what the Codex backend rejects.
func TestBuildResponsesBody_CodexLiteDoesNotDuplicateTools(t *testing.T) {
	tool := `{"type":"function","name":"run","parameters":{"type":"object","properties":{}}}`
	body := `{"model":"gpt-6-sol","tools":[` + tool + `,{"type":"web_search"}],"input":[{"type":"additional_tools","role":"developer","tools":[` + tool + `,{"type":"web_search"}]},{"type":"additional_tools","role":"developer","tools":[` + tool + `]},{"type":"message","role":"user","content":[{"type":"input_text","text":"search"}]}]}`
	req := buildCodexBody(t, body)

	tools := toolList(req)
	if len(tools) != 2 {
		t.Fatalf("tools = %v, want the two distinct definitions only", tools)
	}
	names := map[string]int{}
	for _, item := range tools {
		m, _ := item.(map[string]any)
		name, _ := m["name"].(string)
		kind, _ := m["type"].(string)
		names[kind+":"+name]++
	}
	if names["function:run"] != 1 || names["web_search:"] != 1 {
		t.Errorf("tool definitions = %v, want each declared once", names)
	}
}

// TestBuildResponsesBody_CodexLiteAutoWebSearchFlag: the marker is ours, so it
// is consumed — the tool is registered when it is missing and the field never
// reaches the backend, which would reject it as unknown.
func TestBuildResponsesBody_CodexLiteAutoWebSearchFlag(t *testing.T) {
	t.Run("registers search and drops the marker", func(t *testing.T) {
		req := buildCodexBody(t, `{"model":"gpt-6-sol","_autoCodexWebSearch":true,"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"search"}]}]}`)

		if _, has := req["_autoCodexWebSearch"]; has {
			t.Error("the marker must never be forwarded to the Codex backend")
		}
		tools := toolList(req)
		if len(tools) != 1 {
			t.Fatalf("tools = %v, want the hosted search tool", tools)
		}
		if got, _ := tools[0].(map[string]any)["type"].(string); got != "web_search" {
			t.Errorf("tools[0].type = %q, want web_search", got)
		}
		if hasItemType(req, "additional_tools") {
			t.Errorf("hosted search must not be wrapped into a Lite prefix: %v", inputTypes(req))
		}
	})

	t.Run("does not register search twice", func(t *testing.T) {
		req := buildCodexBody(t, `{"model":"gpt-6-sol","_autoCodexWebSearch":true,"tools":[{"type":"web_search"}],"input":[{"type":"message","role":"user","content":[{"type":"input_text","text":"search"}]}]}`)

		tools := toolList(req)
		if len(tools) != 1 {
			t.Errorf("tools = %v, want the one the caller already declared", tools)
		}
		if _, has := req["_autoCodexWebSearch"]; has {
			t.Error("the marker must never be forwarded to the Codex backend")
		}
	})

	t.Run("marker on a classic model is still consumed", func(t *testing.T) {
		// The marker is ours wherever it lands, and a backend that does not know
		// the field rejects the request over it.
		req := buildCodexBody(t, `{"model":"gpt-5.6-sol","_autoCodexWebSearch":true,"messages":[{"role":"user","content":"hi"}]}`)
		if _, has := req["_autoCodexWebSearch"]; has {
			t.Error("the marker must never be forwarded, whatever the model")
		}
	})
}

// deterministicJSON re-encodes a body with sorted keys so a golden stays stable
// across Go versions, whose map key order is not.
func deterministicJSON(t *testing.T, raw []byte) string {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("unmarshal %s: %v", raw, err)
	}
	out, err := json.Marshal(v, json.Deterministic(true))
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	return string(out)
}

// mustMarshal encodes a decoded fragment back to JSON for a helper that only
// reads text, so a test does not hand-roll the same cast twice.
func mustMarshal(t *testing.T, v any) []byte {
	t.Helper()
	out, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal %v: %v", v, err)
	}
	return out
}
