package payloadcapture

import (
	"bytes"
	"encoding/json"
	"time"
)

// Surface keys serialize in drawer order: the combined byte budget is
// consumed in this order, so whatever is accounted first is what survives a
// large request. response_body is the legacy alias of the client response
// (Cartethyia kept it so old readers still find the body) and is accounted
// last — it names no panel of its own and never writes over the provider
// stages.
const (
	SurfaceRequestBody          = "request_body"
	SurfaceProviderRequestBody  = "provider_request_body"
	SurfaceProviderResponseBody = "provider_response_body"
	SurfaceClientResponseBody   = "client_response_body"
	SurfaceResponseBody         = "response_body"
)

// truncationMarker replaces a body that did not fit the budget. Only a
// surface that HAD a body and lost it is marked — stamping every null surface
// would report truncation for stages that were never captured.
type truncationMarker struct {
	Truncated     bool   `json:"_truncated"`
	OriginalBytes int64  `json:"_original_bytes"`
	Hint          string `json:"_hint"`
}

const truncationHint = "Truncated by the capture cap — raise Settings → Payload capture depth to keep more."

// Frame is one stored capture: the JSON payload inside the compressed frame
// file. The drawer reads frames back through the read API and renders the
// four body panels in declaration order.
type Frame struct {
	RequestID  string `json:"request_id"`
	CapturedAt string `json:"captured_at"`
	ExpiresAt  string `json:"expires_at"`

	RequestBody          json.RawMessage `json:"request_body"`
	ProviderRequestBody  json.RawMessage `json:"provider_request_body"`
	ProviderResponseBody json.RawMessage `json:"provider_response_body"`
	ClientResponseBody   json.RawMessage `json:"client_response_body"`
	// ResponseBody stays null in new frames — the client response is named
	// directly above. The key is kept so a frame from the reference runtime
	// still decodes.
	ResponseBody json.RawMessage `json:"response_body"`

	Stages  int     `json:"stages"`
	Signals Signals `json:"signals"`
}

// BuildInput assembles one frame at finalize time.
type BuildInput struct {
	RequestID  string
	CapturedAt time.Time
	ExpiresAt  time.Time
	Mode       Mode
	Holder     *Holder
	// ClientResponseBody is the assembled response text the handler already
	// materialized for token counting. The holder's own client stage wins
	// when it holds more bytes, because it saw exactly what was written.
	ClientResponseBody []byte
}

// surfaceBody is one stage's collected head plus how many bytes were offered
// in total. When Seen exceeds len(head), the stage overflowed its own cap —
// the head is a partial body that must never be stored as if whole.
type surfaceBody struct {
	key       string
	head      []byte
	seen      int64
	found     bool
	truncated bool
}

// Build shapes a frame without persisting it. Bodies are accounted in drawer
// order against the combined budget; a body that would cross it — or one the
// collector already had to cut — is replaced by a truncation marker. The
// stages bitmask counts only surfaces that kept real content — a marker is
// not capture, so the Usage list never ticks a stage whose panel would open
// with half a body.
func Build(input BuildInput, maxBytes int) *Frame {
	frame := &Frame{
		RequestID:  input.RequestID,
		CapturedAt: input.CapturedAt.UTC().Format(time.RFC3339),
		ExpiresAt:  input.ExpiresAt.UTC().Format(time.RFC3339),
	}
	surfaces := collectSurfaces(input)

	accounted := 0
	var kept [][]byte
	for _, s := range surfaces {
		body, keptStage := fitSurface(s, maxBytes, &accounted)
		var raw json.RawMessage
		if keptStage {
			raw = rawBodyOrString(body)
			if raw == nil {
				keptStage = false
			}
		}
		if !keptStage && s.found && len(s.head) > 0 {
			// The marker needs to land on its own surface, not a null — the
			// drawer must be able to say "there was a body here and this is
			// how big it was".
			raw = markerFor(s)
		}
		assignSurface(frame, s.key, raw)
		if keptStage {
			kept = append(kept, s.head)
			frame.Stages |= stageForSurface(s.key)
		}
	}
	frame.Signals = CountSignals(kept)
	return frame
}

// collectSurfaces gathers the captured heads in drawer order. Metadata mode
// only arms the provider-request stage, so the other surfaces are simply
// absent here and serialize as null — a skipped capture and a disabled
// capture must be distinguishable by the recorded state, never by guessing.
func collectSurfaces(input BuildInput) []surfaceBody {
	out := make([]surfaceBody, 0, 5)
	if input.Holder != nil {
		snap := input.Holder.stagesSnapshot()
		out = appendStage(out, snap, StageRequest, SurfaceRequestBody)
		out = appendStage(out, snap, StageProviderRequest, SurfaceProviderRequestBody)
		out = appendStage(out, snap, StageProviderResponse, SurfaceProviderResponseBody)
		out = appendStage(out, snap, StageClientResponse, SurfaceClientResponseBody)
		// The handler's assembled response text is the client surface for
		// every lane that writes only the bounded ResponseBuf — most of the
		// provider-specific executors. It replaces the holder's head when it
		// is larger, and fills the surface when the holder never got one;
		// dropping it here left the Client Response panel empty on exactly
		// the lanes that needed the fallback most.
		//
		// Full mode only: metadata promises "the provider request line", and
		// this fallback used to hand it the model's answer as well.
		if body := trimmedBody(input.ClientResponseBody); body != nil && input.Holder.Cfg.Mode == ModeFull {
			filled := false
			for i := range out {
				if out[i].key == SurfaceClientResponseBody {
					if len(body) > len(out[i].head) {
						out[i].head = body
						out[i].seen = int64(len(body))
					}
					filled = true
					break
				}
			}
			if !filled {
				out = append(out, surfaceBody{key: SurfaceClientResponseBody, head: body, seen: int64(len(body)), found: true})
			}
		}
		return out
	}
	// No holder (metadata lane without wiring, or capture raced a settings
	// change): the handler's own response text still carries the client
	// stage when present.
	if body := trimmedBody(input.ClientResponseBody); body != nil {
		out = append(out, surfaceBody{key: SurfaceClientResponseBody, head: body, seen: int64(len(body)), found: true})
	}
	return out
}

func appendStage(out []surfaceBody, snap map[int]*Bounded, stage int, key string) []surfaceBody {
	if b, ok := snap[stage]; ok {
		head := b.Bytes()
		out = append(out, surfaceBody{
			key:       key,
			head:      head,
			seen:      b.Seen(),
			found:     true,
			truncated: int64(len(head)) < b.Seen(),
		})
	}
	return out
}

// fitSurface accounts one surface against the remaining budget. Returns the
// stored body (nil when nothing was kept) and whether real content survived.
// A stage the collector already cut short is never stored as a partial body:
// its marker quotes the full offered size instead.
func fitSurface(s surfaceBody, maxBytes int, accounted *int) ([]byte, bool) {
	if !s.found || len(s.head) == 0 || s.truncated {
		return nil, false
	}
	if *accounted+len(s.head) > maxBytes {
		return nil, false
	}
	*accounted += len(s.head)
	return s.head, true
}

// markerFor builds the truncation marker for a surface that lost its body.
func markerFor(s surfaceBody) json.RawMessage {
	marker, err := json.Marshal(truncationMarker{Truncated: true, OriginalBytes: s.seen, Hint: truncationHint})
	if err != nil {
		return nil
	}
	return marker
}

// rawBodyOrString keeps every stored body valid JSON. Request/response bodies
// are usually JSON already and stay raw; a streaming response is SSE text
// ("data: {...}\n\n"), and json.RawMessage would refuse to marshal the frame —
// Write returned failed_write and full-mode capture persisted NOTHING for the
// common streaming path. Non-JSON text is stored as a JSON string, which the
// drawer renders verbatim.
func rawBodyOrString(body []byte) json.RawMessage {
	if len(body) == 0 {
		return nil
	}
	if json.Valid(body) {
		return json.RawMessage(body)
	}
	encoded, err := json.Marshal(string(body))
	if err != nil {
		return nil
	}
	return encoded
}

// assignSurface writes one serialized body to its frame field.
func assignSurface(f *Frame, key string, body json.RawMessage) {
	switch key {
	case SurfaceRequestBody:
		f.RequestBody = body
	case SurfaceProviderRequestBody:
		f.ProviderRequestBody = body
	case SurfaceProviderResponseBody:
		f.ProviderResponseBody = body
	case SurfaceClientResponseBody:
		f.ClientResponseBody = body
	case SurfaceResponseBody:
		f.ResponseBody = body
	}
}

func stageForSurface(key string) int {
	switch key {
	case SurfaceRequestBody:
		return StageRequest
	case SurfaceProviderRequestBody:
		return StageProviderRequest
	case SurfaceProviderResponseBody:
		return StageProviderResponse
	case SurfaceClientResponseBody:
		return StageClientResponse
	}
	return 0
}

// trimmedBody returns b when it holds non-whitespace bytes, else nil.
func trimmedBody(b []byte) []byte {
	if len(bytes.TrimSpace(b)) == 0 {
		return nil
	}
	return b
}
