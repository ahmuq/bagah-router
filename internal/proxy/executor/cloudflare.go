package executor

import (
	json "encoding/json/v2"
	"net/http"
	"strings"
)

// ForwardCloudflareAI serves Workers AI's OpenAI-compatible lane.
//
// Cloudflare rejects array-shaped message content with
//
//	400 AiError: Bad input: oneOf at '/' not met …
//	Type mismatch of '/messages/0/content', 'array' not in 'string' (code 5006)
//
// so every request is normalized before it reaches the wire. This is a
// provider-scoped rule: no other lane's payload is touched, and a body with no
// array content is forwarded byte-for-byte.
func ForwardCloudflareAI(w http.ResponseWriter, req *Request) error {
	req.Body = flattenCloudflareContent(req.Body)
	return ForwardOpenAI(w, req)
}

// flattenCloudflareContent joins the text blocks of every array-shaped
// `messages[].content` into one string, matching upstream
// open-sse/translator/concerns/paramSupport.js STRIP_RULES for cloudflare-ai:
//
//	msg.content.map(b => (b && b.type === 'text' && typeof b.text === 'string') ? b.text : '').join('')
//
// Text blocks contribute their text in order; any other block (image, audio,
// tool result) contributes nothing — Workers AI has no field for it on this
// endpoint, and passing it through is what makes the request fail. A string
// content, or a body that does not parse, is returned untouched.
func flattenCloudflareContent(body []byte) []byte {
	if len(body) == 0 {
		return body
	}
	var payload map[string]any
	if err := json.Unmarshal(body, &payload); err != nil || payload == nil {
		return body
	}
	msgs, ok := payload["messages"].([]any)
	if !ok {
		return body
	}
	changed := false
	for _, raw := range msgs {
		msg, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		parts, ok := msg["content"].([]any)
		if !ok {
			continue
		}
		msg["content"] = flattenContentParts(parts)
		changed = true
	}
	if !changed {
		return body
	}
	out, err := marshalStable(payload)
	if err != nil {
		return body
	}
	return out
}

// flattenContentParts concatenates the text blocks of one content array.
func flattenContentParts(parts []any) string {
	var sb strings.Builder
	for _, part := range parts {
		block, ok := part.(map[string]any)
		if !ok {
			continue
		}
		if typ, _ := block["type"].(string); typ != "text" {
			continue
		}
		if text, ok := block["text"].(string); ok {
			sb.WriteString(text)
		}
	}
	return sb.String()
}
