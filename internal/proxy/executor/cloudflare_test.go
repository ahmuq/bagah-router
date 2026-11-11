package executor

import (
	"context"
	json "encoding/json/v2"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"

	"9router/proxy/internal/providers"
)

func TestFlattenCloudflareContent(t *testing.T) {
	tests := []struct {
		name      string
		body      string
		want      string
		unchanged bool
	}{
		{
			name: "text blocks are concatenated in order",
			body: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"hello "},{"type":"text","text":"world"}]}]}`,
			want: `hello world`,
		},
		{
			name: "non-text blocks contribute nothing",
			body: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"describe "},{"type":"image_url","image_url":{"url":"https://x/y.png"}},{"type":"text","text":"this"}]}]}`,
			want: `describe this`,
		},
		{
			name: "an image-only array becomes an empty string, not an array",
			body: `{"model":"m","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://x/y.png"}}]}]}`,
			want: ``,
		},
		{
			name: "every message is flattened, including assistant and tool roles",
			body: `{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"q"}]},{"role":"assistant","content":[{"type":"text","text":"a"}]},{"role":"tool","content":[{"type":"text","text":"r"}]}]}`,
			want: `q|a|r`,
		},
		{
			name:      "string content is left byte-identical",
			body:      `{"model":"m","messages":[{"role":"user","content":"already a string"}]}`,
			unchanged: true,
		},
		{
			name:      "no messages is left byte-identical",
			body:      `{"model":"m","input":"responses shape"}`,
			unchanged: true,
		},
		{
			name:      "unparseable body is left byte-identical",
			body:      `not json`,
			unchanged: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := flattenCloudflareContent([]byte(tt.body))
			if tt.unchanged {
				if string(got) != tt.body {
					t.Fatalf("body changed: %s", got)
				}
				return
			}
			var payload struct {
				Messages []struct {
					Content string `json:"content"`
				} `json:"messages"`
			}
			if err := json.Unmarshal(got, &payload); err != nil {
				t.Fatalf("decode flattened body: %v (%s)", err, got)
			}
			if len(payload.Messages) == 0 {
				t.Fatalf("messages missing: %s", got)
			}
			var contents []string
			for _, m := range payload.Messages {
				contents = append(contents, m.Content)
			}
			joined := contents[0]
			for _, c := range contents[1:] {
				joined += "|" + c
			}
			if joined != tt.want {
				t.Errorf("content = %q, want %q", joined, tt.want)
			}
		})
	}
}

// The rule must be wired to the provider, not merely available: a request to
// the cloudflare-ai executor has to reach the upstream already flattened.
func TestForwardCloudflareAISendsFlattenedContent(t *testing.T) {
	var sent []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sent, _ = io.ReadAll(r.Body)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"1","choices":[{"message":{"role":"assistant","content":"ok"}}]}`))
	}))
	defer upstream.Close()

	cfg := &providers.ProviderConfig{
		BaseURL:    upstream.URL + "/chat/completions",
		AuthHeader: "Authorization",
		AuthScheme: "bearer",
	}
	req := &Request{
		Ctx:      context.Background(),
		Provider: "cloudflare-ai",
		Config:   cfg,
		APIKey:   "k",
		Body:     []byte(`{"model":"m","messages":[{"role":"user","content":[{"type":"text","text":"a"},{"type":"text","text":"b"}]}]}`),
	}
	rec := httptest.NewRecorder()
	if err := ForwardCloudflareAI(rec, req); err != nil {
		t.Fatalf("forward: %v", err)
	}

	var payload struct {
		Messages []struct {
			Content any `json:"content"`
		} `json:"messages"`
	}
	if err := json.Unmarshal(sent, &payload); err != nil {
		t.Fatalf("decode upstream body: %v (%s)", err, sent)
	}
	if len(payload.Messages) != 1 || payload.Messages[0].Content != "ab" {
		t.Fatalf("upstream content = %#v, want the flattened string %q", payload.Messages, "ab")
	}
}
