package executor

import (
	"bytes"
	"context"
	json "encoding/json/v2"
	"fmt"
	"github.com/google/uuid"
	"io"
	"net/http"
	"runtime"
	"strings"
	"time"

	"9router/proxy/internal/log"
	"9router/proxy/internal/proxy"
)

func parseDataURIMime(uri string) string {
	if strings.HasPrefix(uri, "data:") {
		if idx := strings.Index(uri, ";"); idx > 5 {
			return uri[5:idx]
		}
	}
	return "image/png"
}

func toCommandcodeImageBlock(part map[string]any) map[string]any {
	pType, _ := part["type"].(string)
	if pType == "image_url" {
		var urlStr string
		switch u := part["image_url"].(type) {
		case string:
			urlStr = u
		case map[string]any:
			urlStr, _ = u["url"].(string)
		}
		if urlStr != "" && strings.HasPrefix(urlStr, "data:") {
			mime := parseDataURIMime(urlStr)
			return map[string]any{
				"type":      "image",
				"image":     urlStr,
				"mimeType":  mime,
				"mediaType": mime,
			}
		}
	}
	if pType == "image" {
		if imgStr, ok := part["image"].(string); ok && strings.HasPrefix(imgStr, "data:") {
			mime, _ := part["mimeType"].(string)
			if mime == "" {
				mime = parseDataURIMime(imgStr)
			}
			return map[string]any{
				"type":      "image",
				"image":     imgStr,
				"mimeType":  mime,
				"mediaType": mime,
			}
		}
		if src, ok := part["source"].(map[string]any); ok {
			mediaType, _ := src["media_type"].(string)
			if mediaType == "" {
				mediaType = "image/png"
			}
			data, _ := src["data"].(string)
			if data != "" {
				dataURI := fmt.Sprintf("data:%s;base64,%s", mediaType, data)
				return map[string]any{
					"type":      "image",
					"image":     dataURI,
					"mimeType":  mediaType,
					"mediaType": mediaType,
				}
			}
		}
	}
	return nil
}

// buildCommandcodeBody transforms OpenAI request payload into CommandCode schema
// {threadId, memory, config, params} matching upstream openaiToCommandCodeRequest.
func buildCommandcodeBody(body []byte, model string) ([]byte, error) {
	var m map[string]any
	if err := json.Unmarshal(body, &m); err != nil {
		return body, err
	}

	// If already wrapped in params, ensure required top-level fields
	if _, hasParams := m["params"]; hasParams {
		if _, hasThread := m["threadId"]; !hasThread {
			m["threadId"] = uuid.New().String()
		}
		if _, hasMem := m["memory"]; !hasMem {
			m["memory"] = nil
		}
		if _, ok := m["taste"]; !ok {
			m["taste"] = nil
		}
		if _, ok := m["skills"]; !ok {
			m["skills"] = nil
		}
		if _, ok := m["permissionMode"]; !ok {
			m["permissionMode"] = "standard"
		}
		if _, hasCfg := m["config"]; !hasCfg {
			m["config"] = map[string]any{
				"workingDir":    "/",
				"date":          time.Now().UTC().Format("2006-01-02"),
				"environment":   runtime.GOOS,
				"structure":     []any{},
				"isGitRepo":     false,
				"currentBranch": "",
				"mainBranch":    "",
				"gitStatus":     "",
				"recentCommits": []any{},
			}
		}
		return json.Marshal(m)
	}

	params := map[string]any{
		"model":      model,
		"messages":   []any{},
		"stream":     true,
		"max_tokens": commandcodeMaxTokens(m),
	}
	if temp, ok := m["temperature"]; ok && temp != nil {
		params["temperature"] = temp
	} else {
		params["temperature"] = 0.3
	}
	if top, ok := m["top_p"]; ok && top != nil {
		params["top_p"] = top
	}
	if tools, ok := m["tools"].([]any); ok && len(tools) > 0 {
		params["tools"] = commandcodeTools(convertOpenAIToolsToClaude(tools))
	}
	// Reasoning effort: the client may spell it as the OpenAI
	// reasoning_effort, the Claude output_config.effort, or the nested
	// reasoning.effort (upstream decolua/9router@b114fa9f, CLI v1.88.5). Only a
	// string is read, and the value is clamped to the level set the provider
	// accepts (auto → high, minimal → low, anything outside the set dropped) —
	// an unmapped spelling is rejected by the provider's schema.
	if effort, ok := commandcodeEffort(m); ok {
		params["reasoning_effort"] = effort
	}

	// CommandCode messages require content as array of blocks (never raw string)
	if rawMsgs, ok := m["messages"].([]any); ok {
		messages, system := commandcodeConvertMessages(rawMsgs)
		params["messages"] = messages
		if system != "" {
			params["system"] = system
		}
	} else if rawInput, ok := m["input"].([]any); ok && len(rawInput) > 0 {
		messages, system := commandcodeConvertMessages(rawInput)
		params["messages"] = messages
		if system != "" {
			params["system"] = system
		}
	}

	payload := map[string]any{
		"threadId":       uuid.New().String(),
		"memory":         nil,
		"taste":          nil,
		"skills":         nil,
		"permissionMode": "standard",
		"config": map[string]any{
			"workingDir":    "/",
			"date":          time.Now().UTC().Format("2006-01-02"),
			"environment":   runtime.GOOS,
			"structure":     []any{},
			"isGitRepo":     false,
			"currentBranch": "",
			"mainBranch":    "",
			"gitStatus":     "",
			"recentCommits": []any{},
		},
		"params": params,
	}

	return json.Marshal(payload)
}

// ForwardCommandcode forwards to CommandCode with NDJSON→SSE translation.
func ForwardCommandcode(w http.ResponseWriter, req *Request) error {
	var oreq struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(req.Body, &oreq); err != nil {
		log.Warn("executor", "commandcode unmarshal body", "error", err)
	}

	body := InjectReasoningContent(req.Body, "commandcode")
	reqBody, err := buildCommandcodeBody(body, oreq.Model)
	if err != nil {
		return fmt.Errorf("marshal commandcode body: %w", err)
	}
	// Build request with custom headers (not using proxy.ForwardCommandcode)
	ctx := req.Ctx
	if ctx == nil {
		ctx = context.Background()
	}
	r, err := http.NewRequestWithContext(ctx, "POST", req.Config.BaseURL, bytes.NewReader(reqBody))
	if err != nil {
		return fmt.Errorf("create request: %w", err)
	}
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Authorization", "Bearer "+req.APIKey)
	r.Header.Set("x-session-id", uuid.New().String())
	// Defaults mirror the registry StaticHeaders (command-code@1.96.1,
	// upstream decolua/9router@de47e14a); the loop below lets a configured
	// value win.
	r.Header.Set("User-Agent", "cli")
	r.Header.Set("x-command-code-version", "1.96.1")
	r.Header.Set("x-cli-environment", "production")
	r.Header.Set("x-cli-surface", "cli")
	r.Header.Set("x-taste-learning", "false")
	r.Header.Set("Accept", "text/event-stream")
	if req.Config != nil && req.Config.StaticHeaders != nil {
		for k, v := range req.Config.StaticHeaders {
			r.Header.Set(k, v)
		}
	}
	if r.Header.Get("Accept-Encoding") == "" {
		r.Header.Set("Accept-Encoding", "identity")
	}
	resp, err := req.Client.Do(r)
	if err != nil {
		return fmt.Errorf("upstream request failed: %w", err)
	}
	defer resp.Body.Close()
	proxy.UnwrapIdentityGzip(r, resp)

	if resp.StatusCode != http.StatusOK {
		errBody, readErr := io.ReadAll(io.LimitReader(resp.Body, 1*1024*1024))
		if readErr != nil {
			return &proxy.UpstreamError{StatusCode: resp.StatusCode, Body: []byte("failed to read error body")}
		}
		return &proxy.UpstreamError{StatusCode: resp.StatusCode, Body: errBody}
	}

	if !req.IsStream {
		return handleCommandcodeNonStream(w, req, resp.Body, oreq.Model)
	}
	return handleCommandcodeStream(w, req, resp.Body, oreq.Model)
}
