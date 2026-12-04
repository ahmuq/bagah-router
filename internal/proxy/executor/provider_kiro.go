package executor

import (
	"context"
	json "encoding/json/v2"
	"fmt"
	"net/http"
	"strings"

	"9router/proxy/internal/log"
	"9router/proxy/internal/providers"
	"9router/proxy/internal/proxy"
	"9router/proxy/internal/translator"
)

// ForwardKiro forwards to kiro with AWS EventStream response handling.
// Uses EventStream binary parsing instead of standard SSE.
//
// The kiro.dev gateway only accepts a conversationState envelope and answers
// 400 "Improperly formed request." for anything else, so the OpenAI body is
// translated first (internal/translator.OpenAIToKiro). Bodies that already
// carry a conversationState (MITM passthrough) are forwarded untouched.
func ForwardKiro(w http.ResponseWriter, req *Request) error {
	ctx := req.Ctx
	if ctx == nil {
		ctx = context.Background()
	}

	body, err := kiroUpstreamBody(req)
	if err != nil {
		return err
	}

	resp, err := proxy.ForwardKiro(ctx, req.Client, req.Config, req.APIKey, body, req.IsStream, req.ConnData)
	if err != nil {
		return fmt.Errorf("ForwardKiro: %w", err)
	}
	defer resp.Body.Close()
	if req.IsStream {
		return handleKiroStream(w, req, resp.Body)
	}
	return handleKiroNonStream(w, req, resp.Body)
}

// kiroRequestModel is the model the request asked for: ModelName when the
// caller set it, otherwise the body's `model` field (the live chat path leaves
// ModelName empty).
func kiroRequestModel(req *Request) string {
	if req.ModelName != "" {
		return req.ModelName
	}
	var oreq struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(req.Body, &oreq); err == nil {
		return oreq.Model
	}
	return ""
}
// kiroUpstreamBody translates an OpenAI chat body into the Kiro envelope,
// passing through bodies that already use conversationState.
func kiroUpstreamBody(req *Request) ([]byte, error) {
	var probe map[string]any
	if err := json.Unmarshal(req.Body, &probe); err != nil {
		return nil, fmt.Errorf("ForwardKiro: parse request body: %w", err)
	}
	if _, ok := probe["conversationState"]; ok {
		// Already a Kiro envelope (MITM passthrough) — only clean it.
		return req.Body, nil
	}

	model := kiroRequestModel(req)
	// Drop the provider prefix the client sent (kr/claude-sonnet-4.5).
	if _, after, ok := strings.Cut(model, "/"); ok {
		model = after
	}
	// -thinking / -agentic are 9router fictions, stripped before upstream.
	model = strings.TrimSuffix(model, "-thinking")
	model = strings.TrimSuffix(model, "-agentic")
	if idx := strings.IndexByte(model, '('); idx > 0 {
		model = model[:idx]
	}
	// Anthropic spellings (claude-sonnet-4-5-20250929) 400 on Kiro's data
	// plane; fold them onto the dotted upstream alias.
	model = normalizeKiroUpstreamModelId(model)

	profileArn, authMethod := "", ""
	if req.ConnData != nil {
		if s, ok := req.ConnData["profileArn"].(string); ok {
			profileArn = strings.TrimSpace(s)
		}
		authMethod, _ = req.ConnData["authMethod"].(string)
	}

	out, err := translator.OpenAIToKiro(req.Body, translator.KiroTranslateOptions{
		Model:      model,
		ProfileArn: providers.KiroEffectiveProfileARN(authMethod, profileArn),
	})
	if err != nil {
		log.Error("executor", "kiro translation failed", "model", model, "error", err)
		return nil, &proxy.UpstreamError{
			StatusCode: http.StatusBadRequest,
			Body:       jsonErrorBody(fmt.Sprintf("kiro request could not be built: %v", err), "invalid_request_error", http.StatusBadRequest),
		}
	}
	return out, nil
}
