package executor

import (
	"bytes"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"9router/proxy/internal/log"
	"9router/proxy/internal/providers"
	"9router/proxy/internal/proxy"
	"9router/proxy/internal/translator"
)

// ---- Kiro EventStream → OpenAI SSE ----

// kiroToolCall accumulates one toolUseEvent. Kiro streams the arguments as
// several frames — each carrying a slice of the JSON text under `input` — and
// closes the tool with a `stop: true` frame, so arguments are only complete at
// the end of the stream.
type kiroToolCall struct {
	id      string
	name    string
	inputs  strings.Builder
	emitted bool
}

type kiroStreamState struct {
	toolCallIndex int
	tools         []*kiroToolCall
}

// tool returns the buffer for id, creating it on first sight.
func (s *kiroStreamState) tool(id, name string) *kiroToolCall {
	for _, existing := range s.tools {
		if existing.id == id {
			return existing
		}
	}
	call := &kiroToolCall{id: id, name: name}
	s.tools = append(s.tools, call)
	return call
}

func writeSSE(w io.Writer, data any) error {
	b, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("writeSSE marshal: %w", err)
	}
	if _, err := w.Write([]byte(fmt.Sprintf("data: %s\n\n", string(b)))); err != nil {
		return err
	}
	return nil
}

func handleKiroStream(w http.ResponseWriter, req *Request, upstream io.Reader) error {
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	flusher, _ := w.(http.Flusher)
	esr := providers.NewEventStreamReader(upstream)

	responseID := fmt.Sprintf("chatcmpl-%d", time.Now().UnixNano())
	created := time.Now().Unix()
	state := &kiroStreamState{}

	var accumulatedContent strings.Builder
	var readErr error
	var credits, contextPct float64
	var creditUnit string

	for {
		frame, err := esr.ReadFrame()
		if err != nil {
			log.Error("executor", "kiro eventstream error", "error", err)
			readErr = err
			break
		}
		if frame == nil {
			break
		}

		eventType := frame.Headers[":event-type"]

		switch eventType {
		case "assistantResponseEvent":
			var payload struct {
				Content string `json:"content"`
			}
			if err := json.Unmarshal(frame.Payload, &payload); err != nil {
				continue
			}
			if payload.Content == "" {
				continue
			}
			accumulatedContent.WriteString(payload.Content)

			chunk := map[string]any{
				"id":      responseID,
				"object":  "chat.completion.chunk",
				"created": created,
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"content": payload.Content},
				}},
			}
			if err := writeSSE(w, chunk); err != nil {
				return err
			}
			if flusher != nil {
				flusher.Flush()
			}

		case "reasoningContentEvent":
			var payload struct {
				Text string `json:"text"`
			}
			if err := json.Unmarshal(frame.Payload, &payload); err != nil {
				continue
			}
			if payload.Text == "" {
				continue
			}
			chunk := map[string]any{
				"id":      responseID,
				"object":  "chat.completion.chunk",
				"created": created,
				"choices": []map[string]any{{
					"index": 0,
					"delta": map[string]any{"reasoning_content": payload.Text},
				}},
			}
			if err := writeSSE(w, chunk); err != nil {
				return err
			}
			if flusher != nil {
				flusher.Flush()
			}

		case "toolUseEvent":
			// Kiro fragments one tool call across frames: the first carries only
			// name+toolUseId, the middle frames carry slices of the JSON
			// arguments under `input`, and a final `stop: true` frame closes it.
			// Emitting per frame is what produced `arguments: "{}"`.
			var raw any
			if err := json.Unmarshal(frame.Payload, &raw); err != nil {
				continue
			}
			values := []any{raw}
			if list, ok := raw.([]any); ok {
				values = list
			}
			for _, item := range values {
				value, ok := item.(map[string]any)
				if !ok {
					continue
				}
				name, _ := value["name"].(string)
				name = strings.TrimSpace(name)
				if name == "" {
					continue
				}
				toolUseID, _ := value["toolUseId"].(string)
				if strings.TrimSpace(toolUseID) == "" {
					toolUseID = fmt.Sprintf("call_%d_%d", created, len(state.tools)+1)
				}
				call := state.tool(toolUseID, name)
				switch input := value["input"].(type) {
				case string:
					call.inputs.WriteString(input)
				case map[string]any:
					if encoded, err := json.Marshal(input); err == nil {
						call.inputs.Write(encoded)
					}
				}
			}
		case "meteringEvent":
			// Kiro bills in credits, not tokens; this is the only real cost
			// figure it sends.
			var payload struct {
				Usage float64 `json:"usage"`
				Unit  string  `json:"unit"`
			}
			if json.Unmarshal(frame.Payload, &payload) == nil {
				credits += payload.Usage
				creditUnit = payload.Unit
			}
		case "contextUsageEvent":
			// The share of the model's context window this turn filled. It is
			// the only input-size figure Kiro reports; Kiro sends no token
			// counts and no cache counts.
			var payload struct {
				Percentage float64 `json:"contextUsagePercentage"`
			}
			if json.Unmarshal(frame.Payload, &payload) == nil {
				contextPct = payload.Percentage
			}
		}
	}
	// Tool calls are only complete once the stream ends, so emit them here with
	// the fully reassembled arguments.
	for _, call := range state.tools {
		if call.emitted {
			continue
		}
		arguments := strings.TrimSpace(call.inputs.String())
		if arguments == "" {
			arguments = "{}"
		}
		chunk := map[string]any{
			"id":      responseID,
			"object":  "chat.completion.chunk",
			"created": created,
			"choices": []map[string]any{{
				"index": 0,
				"delta": map[string]any{
					"tool_calls": []map[string]any{{
						"index": state.toolCallIndex,
						"id":    call.id,
						"type":  "function",
						"function": map[string]any{
							"name":      call.name,
							"arguments": arguments,
						},
					}},
				},
			}},
		}
		call.emitted = true
		state.toolCallIndex++
		if err := writeSSE(w, chunk); err != nil {
			return err
		}
		if flusher != nil {
			flusher.Flush()
		}
	}

	finishReason := "stop"
	if state.toolCallIndex > 0 {
		finishReason = "tool_calls"
	}
	done := map[string]any{
		"id":      responseID,
		"object":  "chat.completion.chunk",
		"created": created,
		"choices": []map[string]any{{
			"index":         0,
			"delta":         map[string]any{},
			"finish_reason": finishReason,
		}},
	}
	if err := writeSSE(w, done); err != nil {
		return err
	}
	if _, err := w.Write([]byte("data: [DONE]\n\n")); err != nil {
		return err
	}
	if flusher != nil {
		flusher.Flush()
	}

	// Kiro reports no token counts. contextUsagePercentage of the model's
	// context window is the closest real input figure; 0 leaves the caller's
	// body-size estimate in place.
	inputTokens := 0
	if window := providers.GetCapabilitiesForModel("kiro", kiroCatalogModel(kiroRequestModel(req))).ContextWindow; window > 0 && contextPct > 0 {
		inputTokens = int(contextPct / 100 * float64(window))
	}
	outputTokens := len(accumulatedContent.String()) / 4
	translator.SetUsage(req.Ctx, &translator.OpenAIUsage{
		PromptTokens:     inputTokens,
		CompletionTokens: outputTokens,
	})
	if credits > 0 {
		// shortcut: credits only reach the log; the usage tables have no
		// column for them. Add one (schema change) to show them in the dashboard.
		log.Info("executor", "kiro metering", "credits", credits, "unit", creditUnit,
			"context_pct", contextPct, "input_tokens", inputTokens)
	}

	return readErr
}

// kiroCatalogModel maps the requested model onto its catalog key: the
// provider prefix and the 9router-only -thinking/-agentic suffixes go, the
// dashed spelling stays (the dotted upstream alias is not a catalog key).
func kiroCatalogModel(model string) string {
	if _, after, ok := strings.Cut(model, "/"); ok {
		model = after
	}
	model = strings.TrimSuffix(model, "-thinking")
	return strings.TrimSuffix(model, "-agentic")
}

// sseCollectWriter is an http.ResponseWriter that keeps only the body. It lets
// a handler that must emit SSE internally be reused for a non-streaming
// request, whose frames are folded afterwards. The header and status are
// discarded: the non-streaming path owns the real response headers.
type sseCollectWriter struct {
	buf bytes.Buffer
}

func (w *sseCollectWriter) Header() http.Header { return http.Header{} }

func (w *sseCollectWriter) WriteHeader(int) {}

func (w *sseCollectWriter) Write(b []byte) (int, error) { return w.buf.Write(b) }

// handleKiroNonStream answers a `stream:false` request. Kiro's gateway speaks
// only EventStream, so the frames are produced exactly as they are for a
// streaming client and then folded into one chat.completion. Without this the
// client received `Content-Type: text/event-stream` and a body its
// JSON.parse could not read (issue #41).
func handleKiroNonStream(w http.ResponseWriter, req *Request, upstream io.Reader) error {
	collect := &sseCollectWriter{}
	// A clean end of stream surfaces as io.EOF once the last frame is
	// consumed, which is the normal case here and not a failure; anything
	// else is a real read error and must not be answered as a completion.
	if err := handleKiroStream(collect, req, upstream); err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	folded, ok := sseToOpenAIJSON(collect.buf.Bytes())
	if !ok {
		return proxy.UpstreamFailure(http.StatusBadGateway, proxy.NoCompletionInStream)
	}
	return jsonResponse(req.Ctx, w, bytes.NewReader(folded), req.TranslateResp, req.ResponseBuf)
}
