package chat

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"9router/proxy/internal/constants"
	json "9router/proxy/internal/fastjson"
	"9router/proxy/internal/guardrails"
	"9router/proxy/internal/handlers/shared"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/log"
	"9router/proxy/internal/payloadcapture"
	"9router/proxy/internal/providers"
	internalproxy "9router/proxy/internal/proxy"
	"9router/proxy/internal/proxy/executor"
	"9router/proxy/internal/semanticcache"
	"9router/proxy/internal/shutdown"
	"9router/proxy/internal/translator"
)

// forwardRequest sends the request to the upstream provider and streams/pipes the response.
func (h *ChatHandler) forwardRequest(
	ctx context.Context,
	w http.ResponseWriter,
	cfg *providers.ProviderConfig,
	apiKey string,
	body []byte,
	isStream bool,
	translateResponse bool,
	metrics *streamMetrics,
	// httpClient is the connection's client, proxy pool included. It is a
	// parameter because falling back to h.Client here would dial the provider
	// directly for every provider without a custom executor — the assigned
	// pool would look bound in the dashboard and never be used.
	httpClient *http.Client,
	provider string,
) error {
	// A nil client means the caller had no connection context; the shared one
	// is the only sensible default.
	if httpClient == nil {
		httpClient = h.Client
	}
	// OpenAI-compat Gemini endpoints validate tool schemas as strictly as the
	// native one — sanitize tools so no unsupported JSON-Schema keyword reaches
	// them ("Invalid tool parameters" fix).
	if cfg.IsGeminiOpenAICompat() {
		if sanitized, serr := translator.SanitizeOpenAITools(body); serr == nil && sanitized != nil {
			body = sanitized
		}
	}
	// Strict pattern validation: strip regex lookarounds and malformed patterns
	// that OpenAI, DeepSeek, and strict JSON Schema validators reject with HTTP 400.
	var bodyMap map[string]any
	if err := json.Unmarshal(body, &bodyMap); err == nil {
		if tools, ok := bodyMap["tools"].([]any); ok && len(tools) > 0 {
			if normalized, removed := translator.NormalizeToolSchemasForProvider(provider, tools); removed > 0 {
				bodyMap["tools"] = normalized
				log.Debug("tool_schema", "stripped invalid patterns", "provider", provider, "removed", removed)
				if newBody, err := json.Marshal(bodyMap); err == nil {
					body = newBody
				}
			}
		}
	}
	// Nous Portal thinking dialect and attribution tags (upstream NOUS_ATTRIBUTION / PR #4770 / thinkingUnified)
	body = providers.ApplyNousThinking(body, provider)
	if apiKey != "" && providers.ShouldApplyNousAttribution(cfg.BaseURL) {
		body = providers.ApplyNousAttribution(body)
	}
	// The provider-request stage records the body this attempt actually sent
	// upstream — after every sanitize, translation and per-provider rewrite
	// above. The payloadcapture holder no-ops when capture is off.
	payloadcapture.FromContext(ctx).Add(payloadcapture.StageProviderRequest, body)
	resp, err := internalproxy.ForwardOpenAI(ctx, httpClient, cfg, apiKey, body, isStream)
	if err != nil {
		return fmt.Errorf("forward to upstream: %w", err)
	}

	var bodyCloser io.Closer = resp.Body
	defer func() {
		if bodyCloser != nil {
			bodyCloser.Close()
		}
	}()

	if resp.StatusCode != http.StatusOK {
		respBody, err := io.ReadAll(io.LimitReader(resp.Body, constants.UpstreamErrLimit))
		if err != nil {
			return fmt.Errorf("read upstream error body: %w", err)
		}
		// A failed upstream still answered: keep its body as the provider
		// stage so the drawer can show the refusal, not just the gateway's
		// wrapper around it. The client stage stays empty — what the client
		// received is the gateway's own error shape, written later.
		holderAdd := payloadcapture.FromContext(ctx)
		holderAdd.Add(payloadcapture.StageProviderResponse, respBody)
		return &upstreamError{StatusCode: resp.StatusCode, Body: respBody, Header: resp.Header}
	}

	start := time.Now()
	if metrics == nil {
		metrics = &streamMetrics{}
	}
	if isStream {
		contentType := resp.Header.Get("Content-Type")
		if !strings.HasPrefix(strings.ToLower(contentType), "text/event-stream") {
			// Upstream returned non-streaming response (e.g. JSON error with 200 OK)
			log.Warn("stream", "non-stream response", "contentType", contentType)
			return h.handleJSONResponse(ctx, w, resp.Body, translateResponse, metrics)
		}
		// Wrap with SSE stall detection
		stallReader := internalproxy.NewStallReaderWithContext(ctx, resp.Body, cfg.ResolveStallTimeout(internalproxy.ResolveDefaultStallTimeout()), "upstream")
		bodyCloser = stallReader
		return h.handleStreamResponse(ctx, w, stallReader, translateResponse, start, metrics)
	}
	return h.handleJSONResponse(ctx, w, resp.Body, translateResponse, metrics)
}

// noteReportedModel records the first model name an upstream response names,
// so a row can show "Reported by upstream" when the two disagree. Chunks and
// error bodies share the same tiny probe: a body that does not parse simply
// answers empty and the field stays unset.
func noteReportedModel(metrics *shared.StreamMetrics, body []byte) {
	if metrics == nil || metrics.ReportedModel != "" || len(body) == 0 {
		return
	}
	var probe struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &probe); err == nil {
		metrics.ReportedModel = probe.Model
	}
}

// handleStreamResponse pipes SSE chunks from upstream to the client.
func (h *ChatHandler) handleStreamResponse(ctx context.Context, w http.ResponseWriter, upstream io.Reader, translate bool, startTime time.Time, metrics *streamMetrics) error {
	holder := payloadcapture.FromContext(ctx)
	// A /v1/responses client needs Responses events, and translate marks a
	// Claude client, so this branch is decided by the client format alone. It
	// runs before the header write because the bridge owns its own writer.
	if translator.NeedsResponsesBridge(ctx) {
		// The bridge bounds its own wait for the deferred completion (see
		// ResponsesBridge.CompletionPending and the completion watchdog), so a
		// second deadline wrapped around the same read would only be a
		// duplicate timer racing the first one to the same terminal event.
		return executor.StreamChatToResponses(ctx, w, upstream, startTime, &metrics.TTFT, &metrics.ResponseBuf)
	}

	// Peek before the header write. A 200 whose stream opens with an error
	// frame, an immediate EOF, keep-alives only, or a bare [DONE] carries no
	// turn — but once `200 text/event-stream` is committed the failure can only
	// be relayed: combo fallback is over and the account is billed and cooled
	// down for a reply it never gave. Refusing here keeps the decision
	// reversible, so the 502 travels back to the account/model loop.
	//
	// The returned reader replays the peeked bytes exactly, so a healthy stream
	// reaches the client byte for byte.
	_, replayed, peekErr := internalproxy.PeekFirstStreamEvent(ctx, upstream, 0)
	if peekErr != nil {
		return peekErr
	}
	upstream = replayed

	hw := internalproxy.NewHeartbeatWriter(ctx, w, 0)
	defer hw.Close()
	flusher := internalproxy.WriteSSEHeaders(hw)

	if !translate {
		// Passthrough still repairs id-less tool-call fragments: a provider
		// opening a new tool-call index without an id aborts strict
		// OpenAI-compatible clients mid-turn (upstream 95c9d03e).
		toolFill := internalproxy.NewStreamToolCallIDFill()
		err := internalproxy.ScanStream(upstream, func(payload []byte) {
			if patched, changed := toolFill.Fill(payload); changed {
				payload = patched
			}
			if metrics.TTFT == 0 {
				metrics.TTFT = time.Since(startTime).Milliseconds()
			}
			// Capture is cheaper than the frame framing itself: the payload
			// is the provider's chunk; the frame is what the client receives.
			holder.Add(payloadcapture.StageProviderResponse, payload)
			noteReportedModel(metrics, payload)
			frame := append([]byte("data: "), payload...)
			frame = append(frame, '\n', '\n')
			holder.Add(payloadcapture.StageClientResponse, frame)
			metrics.ResponseBuf.Write(frame)
			metrics.NoteOutput(time.Now())
			_, _ = hw.Write(frame)
			if flusher != nil {
				flusher.Flush()
			}
			// Only a chunk carrying the JSON `"usage"` key can yield usage:
			// every parser below unmarshals a struct with a `json:"usage"`
			// field. The guard skips a full unmarshal per content chunk — the
			// vast majority of a stream — for one substring search.
			if bytes.Contains(payload, []byte(`"usage"`)) {
				if usage := translator.ParseResponseUsage(payload); usage != nil {
					translator.SetUsage(ctx, usage)
				}
			}
		})
		if err != nil {
			return err
		}
		return nil
	}

	sessionKey := translator.NewSessionKey("stream")
	// Seed with requested model so message_start echoes client's model (decolua/9router#3693)
	if reqModel := translator.RequestedModelFromContext(ctx); reqModel != "" {
		translator.SeedStreamState(sessionKey, reqModel)
	}
	defer func() {
		if endChunk := translator.EnsureStreamClosed(sessionKey); len(endChunk) > 0 {
			hw.Write(endChunk)
			if flusher != nil {
				flusher.Flush()
			}
		}
		translator.ClearStreamState(sessionKey)
	}()
	finished := false
	err := internalproxy.ScanStream(upstream, func(chunk []byte) {
		holder.Add(payloadcapture.StageProviderResponse, chunk)
		noteReportedModel(metrics, chunk)
		translated, err := translator.TranslateOpenAIToClaudeStreamSession(sessionKey, chunk)
		if err != nil {
			log.Error("stream", "translate error", "error", err)
			return
		}
		if translated == nil {
			return
		}
		if bytes.Contains(translated, []byte("[DONE]")) {
			finished = true
		}
		if metrics.TTFT == 0 {
			metrics.TTFT = time.Since(startTime).Milliseconds()
		}
		holder.Add(payloadcapture.StageClientResponse, translated)
		metrics.ResponseBuf.Write(translated)
		metrics.NoteOutput(time.Now())
		hw.Write(translated)
		if flusher != nil {
			flusher.Flush()
		}
	})
	// A shutdown abort cuts the stream mid-way. End it with the same terminator
	// a natural finish emits, so the client sees a clean [DONE] instead of a
	// truncated stream (the stall reader already closed the upstream body).
	if shutdown.Fired() && !finished {
		hw.Write([]byte("data: [DONE]\n\n"))
		if flusher != nil {
			flusher.Flush()
		}
	}
	// Pull actual accumulated usage (incl. cached tokens) out of the session so
	// the log sees real numbers instead of the fallback estimate.
	if usage := translator.GetStreamUsage(sessionKey); usage != nil {
		translator.SetUsage(ctx, usage)
	}
	return err
}

// sseToClaudeJSON aggregates OpenAI SSE chunks into a single chat.completion JSON for forced-SSE handling.
// Port of executor/codebuddy.go sseToOpenAIJSON for chatCore forced-SSE fix (decolua/9router#3683).
func sseToClaudeJSON(raw []byte) ([]byte, bool) {
	var chunks []map[string]any
	var streamErr map[string]any
	for _, line := range strings.Split(string(raw), "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "data:") {
			continue
		}
		payload := strings.TrimSpace(trimmed[5:])
		if payload == "" || payload == "[DONE]" {
			continue
		}
		var chunk map[string]any
		if err := json.Unmarshal([]byte(payload), &chunk); err != nil {
			continue
		}
		if e, ok := chunk["error"]; ok {
			streamErr, _ = e.(map[string]any)
			continue
		}
		chunks = append(chunks, chunk)
	}
	if streamErr != nil {
		b, _ := json.Marshal(map[string]any{"error": streamErr})
		return b, true
	}
	if len(chunks) == 0 {
		return nil, false
	}
	var contentParts, reasoningParts []string
	toolCallIdx := map[int]map[string]any{}
	var toolCalls []map[string]any
	finishReason := "stop"
	var usage any
	var first map[string]any
	for _, chunk := range chunks {
		if first == nil {
			first = chunk
		}
		choices, _ := chunk["choices"].([]any)
		if len(choices) == 0 {
			continue
		}
		choice, _ := choices[0].(map[string]any)
		delta, _ := choice["delta"].(map[string]any)
		if c, ok := delta["content"].(string); ok && c != "" {
			contentParts = append(contentParts, c)
		}
		if r, ok := delta["reasoning_content"].(string); ok && r != "" {
			reasoningParts = append(reasoningParts, r)
		}
		if fr, ok := choice["finish_reason"].(string); ok {
			finishReason = fr
		}
		if u, ok := chunk["usage"]; ok {
			usage = u
		}
		if tcs, ok := delta["tool_calls"].([]any); ok {
			for _, tcAny := range tcs {
				tc, _ := tcAny.(map[string]any)
				idx, _ := tc["index"].(float64)
				entry, ok := toolCallIdx[int(idx)]
				if !ok {
					entry = map[string]any{
						"id":       "",
						"type":     "function",
						"function": map[string]any{"name": "", "arguments": ""},
					}
					toolCallIdx[int(idx)] = entry
					toolCalls = append(toolCalls, entry)
				}
				if id, ok := tc["id"].(string); ok && id != "" {
					entry["id"] = id
				}
				if fn, ok := tc["function"].(map[string]any); ok {
					fEntry, _ := entry["function"].(map[string]any)
					if n, ok := fn["name"].(string); ok && n != "" {
						if existing, _ := fEntry["name"].(string); existing == "" {
							fEntry["name"] = n
						} else {
							fEntry["name"] = existing + n
						}
					}
					if a, ok := fn["arguments"].(string); ok && a != "" {
						existing, _ := fEntry["arguments"].(string)
						fEntry["arguments"] = existing + a
					}
				}
			}
		}
	}
	msg := map[string]any{"role": "assistant"}
	content := strings.Join(contentParts, "")
	if content == "" {
		if len(toolCalls) > 0 {
			msg["content"] = nil
		} else {
			msg["content"] = ""
		}
	} else {
		msg["content"] = content
	}
	if len(toolCalls) > 0 {
		msg["tool_calls"] = toolCalls
	}
	if len(reasoningParts) > 0 {
		msg["reasoning_content"] = strings.Join(reasoningParts, "")
	}
	if usage == nil {
		usage = map[string]any{"prompt_tokens": 0, "completion_tokens": len(content) / 4}
	}
	id := "chatcmpl-0"
	if first != nil {
		if v, ok := first["id"].(string); ok && v != "" {
			id = v
		}
	}
	model := "gpt-4o"
	if first != nil {
		if v, ok := first["model"].(string); ok && v != "" {
			model = v
		}
	}
	created := int64(0)
	if first != nil {
		if v, ok := first["created"].(float64); ok {
			created = int64(v)
		}
	}
	resp := map[string]any{
		"id":      id,
		"object":  "chat.completion",
		"created": created,
		"model":   model,
		"choices": []map[string]any{{
			"index":         0,
			"message":       msg,
			"finish_reason": finishReason,
		}},
		"usage": usage,
	}
	b, _ := json.Marshal(resp)
	return b, true
}

// handleJSONResponse forwards a non-streaming JSON response.
func (h *ChatHandler) handleJSONResponse(ctx context.Context, w http.ResponseWriter, upstream io.Reader, translate bool, metrics *streamMetrics) error {
	holder := payloadcapture.FromContext(ctx)
	body, err := io.ReadAll(io.LimitReader(upstream, constants.MaxUpstreamBodyBytes))
	if err != nil {
		return fmt.Errorf("read upstream response body: %w", err)
	}
	// The provider stage is the undecorated upstream body — unwrapping and
	// folding below are gateway transformations the provider never spoke.
	holder.Add(payloadcapture.StageProviderResponse, body)
	noteReportedModel(metrics, body)

	body = translator.UnwrapClineEnvelope(body)

	// An SSE-only upstream ignores `stream:false` and answers with an event
	// stream anyway. Fold it into one chat.completion before validating, so
	// a stream that never carried a completion is a failure the fallback
	// layer can act on rather than a 200 the client reads as an empty
	// answer (port of executor codebuddy.go sseToOpenAIJSON, #3683).
	if internalproxy.LooksLikeSSE(body) {
		folded, ok := sseToClaudeJSON(body)
		if !ok {
			return internalproxy.UpstreamFailure(http.StatusBadGateway, internalproxy.NoCompletionInStream)
		}
		body = folded
	} else if leadingJSON, ok := extractLeadingJSONObject(body); ok {
		// Defensive: some upstreams return a valid JSON object followed by a stray
		// SSE frame (e.g. `{...}data: [DONE]`) on non-streaming requests (#4733).
		body = leadingJSON
	}

	if armed, canFallback := internalproxy.ZeroContentProbe(ctx); armed && internalproxy.IsZeroContentResponse(body) {
		if canFallback {
			return &internalproxy.ZeroContentError{Body: body}
		}
		// The last member of a combo serves its zero-content response normally (FR3).
	} else if err := internalproxy.EmptyUpstreamError(body); err != nil && !internalproxy.EmptyCompletionAllowed(ctx) {
		return err
	}

	if metrics != nil {
		metrics.ResponseBuf.Write(body)
	}

	// Outbound guardrails: the last point before the answer reaches the client.
	// It sits after the empty-response check so a blocked body is not mistaken
	// for a provider failure, and before the translate step so the policy sees
	// the model's own words rather than a reshaped envelope.
	filtered, gerr := guardrails.ApplyBuffered(ctx, body)
	if gerr != nil {
		return guardrailBlockedError()
	}
	body = filtered
	// vLLM ends a turn that called tools (named tool_choice) with a plain
	// finish_reason "stop"; agent loops read that as the final answer and
	// stop. Normalize it to tool_calls here, before any client dialect is
	// rendered, so the OpenAI, Responses-bridge and Claude-translation
	// (stop_reason tool_use) paths all send the corrected reason.
	body = translator.NormalizeToolCallFinish(body)

	// A /v1/responses client on a Chat Completions upstream needs the answer in
	// the Responses shape; translate marks a Claude client, which it is not.
	if translator.NeedsResponsesBridge(ctx) {
		return h.respondAsResponses(ctx, w, body)
	}

	if !translate {
		// The !translate path serves both OpenAI bodies (/v1/chat/completions,
		// translateResponse hardcoded false) and Claude bodies (claude/anthropic
		// providers). ParseResponseUsage handles both formats.
		if usage := translator.ParseResponseUsage(body); usage != nil {
			translator.SetUsage(ctx, usage)
		} else if usage := translator.ParseOllamaUsage(body); usage != nil {
			// Ollama's native shape carries its counters at the top level, not
			// under `usage`, so ParseResponseUsage finds nothing there.
			translator.SetUsage(ctx, usage)
		}
		if h.SemanticCache != nil && h.SemanticCache.Enabled() {
			if cachedReq := semanticcache.CachedRequestFromContext(ctx); cachedReq != nil {
				_ = h.SemanticCache.Store(ctx, cachedReq, body, "application/json")
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusOK)
		holder.Add(payloadcapture.StageClientResponse, body)
		w.Write(body)
		return nil
	}

	translated, usage, err := translator.TranslateOpenAIToClaude(body)
	if err == nil && usage != nil {
		translator.SetUsage(ctx, usage)
	}
	if err != nil || translated == nil {
		errMsg := "failed to translate upstream response to Claude format"
		if err != nil {
			errMsg = errMsg + ": " + err.Error()
		}
		log.Error("json", "translate error", "msg", errMsg)
		handlerutil.WriteJSONError(w, http.StatusBadGateway, errMsg)
		return errors.New(errMsg)
	}
	if h.SemanticCache != nil && h.SemanticCache.Enabled() {
		if cachedReq := semanticcache.CachedRequestFromContext(ctx); cachedReq != nil {
			_ = h.SemanticCache.Store(ctx, cachedReq, translated, "application/json")
		}
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	holder.Add(payloadcapture.StageClientResponse, translated)
	w.Write(translated)
	return nil
}

// respondAsResponses writes a non-streaming Chat Completions body to a
// /v1/responses client in the Response shape it expects. A body the converter
// rejects is relayed unchanged rather than dropped: a body in the wrong shape
// still lets the client report the failure, an empty 200 tells it nothing.
func (h *ChatHandler) respondAsResponses(ctx context.Context, w http.ResponseWriter, body []byte) error {
	// A Responses client that asked for a single JSON can still be handed an
	// SSE stream when the provider forces one (Codex does). Aggregate it
	// first rather than answering a client that expects JSON with a stream.
	if internalproxy.LooksLikeSSE(body) {
		if aggregated, ok := sseToClaudeJSON(body); ok {
			body = aggregated
		}
	}
	converted, err := translator.ChatResponseToResponses(body)
	if err == nil {
		if usage := translator.ParseResponseUsage(body); usage != nil {
			translator.SetUsage(ctx, usage)
		}
		body = converted
	} else {
		log.Error("chat", "responses json translate error", "error", err)
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	w.Write(body)
	return nil
}

// extractLeadingJSONObject extracts the first balanced top-level JSON object from a byte slice
// that may have trailing SSE framing (e.g. `{...}data: [DONE]\n\n`). Upstream #5384 (#4733).
func extractLeadingJSONObject(b []byte) ([]byte, bool) {
	start := bytes.IndexByte(b, '{')
	if start == -1 {
		return nil, false
	}
	depth := 0
	inString := false
	escaped := false

	for i := start; i < len(b); i++ {
		ch := b[i]
		if escaped {
			escaped = false
			continue
		}
		if ch == '\\' {
			escaped = true
			continue
		}
		if ch == '"' {
			inString = !inString
			continue
		}
		if inString {
			continue
		}
		switch ch {
		case '{':
			depth++
		case '}':
			depth--
			if depth == 0 {
				candidate := b[start : i+1]
				var check any
				if json.Unmarshal(candidate, &check) == nil {
					// Only report stripped if there actually was trailing content
					if i+1 < len(b) && len(bytes.TrimSpace(b[i+1:])) > 0 {
						return candidate, true
					}
					return nil, false
				}
				return nil, false
			}
		}
	}
	return nil, false
}
