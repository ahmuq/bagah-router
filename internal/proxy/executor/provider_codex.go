package executor

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"9router/proxy/internal/providers"
	"9router/proxy/internal/proxy"
)

// ForwardCodex forwards to codex using Responses API format.
// Transforms Chat Completions body → Responses API body before forwarding.
func ForwardCodex(w http.ResponseWriter, req *Request) error {
	transformedBody, _, err := buildResponsesBody(req.Body)
	if err != nil {
		return fmt.Errorf("transform body: %w", err)
	}
	// The Lite shape and the header that announces it are decided together:
	// the shaping function is the one place that knows whether hosted search
	// took precedence, and a header that disagrees with the body makes the
	// backend parse it as the other shape.
	responsesLite := false
	if req.Provider != "perplexity-agent" {
		transformedBody, responsesLite, err = shapeCodexResponsesBody(transformedBody, codexLiteRequested(req.Ctx))
		if err != nil {
			return fmt.Errorf("shape Codex body: %w", err)
		}
	}
	// The ChatGPT Codex backend rejects a max_output_tokens it did not ask
	// for; every chat-completions client sends one, so drop it here (#48).
	transformedBody = stripCodexUnsupportedTokenParams(transformedBody)
	// Only now that the "(level)" suffix is gone can the catalog id be mapped
	// to its wire id, so this has to follow the transform rather than precede it.
	transformedBody = rewriteCodexUpstreamModel(transformedBody)
	cfg, transformedBody := applyCodexCompact(req.Config, transformedBody)
	ctx := req.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	resp, err := proxy.ForwardCodex(ctx, req.Client, cfg, req.APIKey, transformedBody, req.IsStream, req.ConnData, responsesLite)
	if err != nil {
		return fmt.Errorf("ForwardCodex: %w", err)
	}
	defer resp.Body.Close()
	return handleCodexStream(w, req, resp.Body)
}

// applyCodexCompact routes a compaction request to the codex /compact endpoint
// and strips the marker from the body, porting open-sse/executors/codex.js
// transformRequest + buildUrl. Without it the flag would ride upstream as an
// unknown field and the request would take the normal /responses path, so the
// client would get an answer where it asked for a compacted transcript.
func applyCodexCompact(cfg *providers.ProviderConfig, body []byte) (*providers.ProviderConfig, []byte) {
	var envelope map[string]any
	if err := json.Unmarshal(body, &envelope); err != nil {
		return cfg, body
	}
	compact, ok := envelope["_compact"].(bool)
	if !ok || !compact {
		return cfg, body
	}
	delete(envelope, "_compact")
	out, err := json.Marshal(envelope)
	if err != nil {
		return cfg, body
	}
	cloned := *cfg
	cloned.BaseURL = strings.TrimRight(cloned.BaseURL, "/") + "/compact"
	return &cloned, out
}
