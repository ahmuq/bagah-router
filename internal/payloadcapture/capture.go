// Package payloadcapture stores bounded, durable request/response payload
// frames behind the Usage drawer — the port of Cartethyia's
// src/observability/payload-capture.ts.
//
// A frame holds up to four body surfaces of one request: what the client
// sent, what the gateway sent the provider, what the provider answered, and
// what the client received. Bodies are stored verbatim — redacting a captured
// body makes it indistinguishable from a body that was really sent, and a
// memory-review pass would then quote destroyed evidence (see Cartethyia's
// redaction.ts note). Privacy is enforced by the mode switch (off by default)
// and the retention window, not by string sniffing.
package payloadcapture

import (
	"bytes"
	"context"
	"sync"
	"time"
)

// Stage bits, one per body surface. Order is fixed wire contract: the drawer
// renders panels in this order and the Usage list ticks icons from the same
// bits. responseBody (the legacy alias) folds into StageClientResponse and
// never names a panel of its own.
const (
	StageRequest          = 1
	StageProviderRequest  = 2
	StageProviderResponse = 4
	StageClientResponse   = 8
)

// Mode of capture. none keeps no bodies (the default — an install that never
// asked for capture must not store prompt text); metadata keeps only the
// provider request line so an operator can see what was dispatched without
// storing conversation content; full keeps every stage the pipeline captured.
type Mode string

const (
	ModeNone     Mode = "none"
	ModeMetadata Mode = "metadata"
	ModeFull     Mode = "full"
)

// Depth bounds the combined byte budget of one frame. Cartethyia default is
// 16 MiB per capture; on the 1 vCPU box this gateway ships for, that is a
// memory spike per request in exchange for bodies most reviews never open, so
// the ladder starts far lower and stays operator-raised.
type Depth string

const (
	DepthMinimum  Depth = "minimum"
	DepthModerate Depth = "moderate"
	DepthMaximum  Depth = "maximum"
)

// MaxBytes returns the combined post-serialization budget for one frame.
func (d Depth) MaxBytes() int {
	switch d {
	case DepthModerate:
		return 1 << 20 // 1 MiB
	case DepthMaximum:
		return 8 << 20 // 8 MiB
	default:
		return 64 << 10 // 64 KiB
	}
}

// ParseMode defaults to none: a stored value this build does not know is an
// instruction to store nothing, not to store everything.
func ParseMode(v string) Mode {
	switch Mode(v) {
	case ModeMetadata:
		return ModeMetadata
	case ModeFull:
		return ModeFull
	default:
		return ModeNone
	}
}

// ParseDepth defaults to minimum for the same fail-closed reason.
func ParseDepth(v string) Depth {
	switch Depth(v) {
	case DepthModerate:
		return DepthModerate
	case DepthMaximum:
		return DepthMaximum
	default:
		return DepthMinimum
	}
}

const (
	// DefaultRetention is one hour: a frame is the only record of what a
	// request actually sent and received, and the window has to outlast the
	// time between noticing a bad response and opening the drawer. Cartethyia
	// raised the same window from fifteen minutes for exactly that reason.
	DefaultRetention = time.Hour
	// MaxRetention caps the operator's window at a week — the largest value
	// the reclaim pass's damaged-file bound can still reason about.
	MaxRetention = 7 * 24 * time.Hour
	// MinRetention keeps the window from being a no-op rounding error.
	MinRetention = time.Minute
)

// ClampRetention bounds a configured window. A value that fails to parse or
// falls outside the bounds falls back to the default rather than disabling
// retention (which would leak disk forever) or nearing zero (which would make
// the drawer empty by the time an operator clicked it).
func ClampRetention(d time.Duration) time.Duration {
	if d <= 0 || d < MinRetention {
		return DefaultRetention
	}
	if d > MaxRetention {
		return MaxRetention
	}
	return d
}

// CaptureState names every terminal outcome a capture can have, so the drawer
// can say why a panel is empty. From the client, "capture off" and "capture
// broken" look identical — both are four blank panels — and they need
// different fixes.
type CaptureState string

const (
	StateCaptured           CaptureState = "captured"
	StateCapturedMetadata   CaptureState = "captured_metadata"
	StateSkippedModeNone    CaptureState = "skipped_mode_none"
	StateSkippedNotTerminal CaptureState = "skipped_not_terminal"
	StateFailedWrite        CaptureState = "failed_write"
	StateFailedBacklog      CaptureState = "failed_backlog"
)

// Bounded is a head-keeping buffer for one stage's body. Once the per-stage
// cap is reached the bytes are counted and dropped: a partial head would be
// raw JSON text where the drawer renders a structured panel, so a surface is
// kept whole or marked truncated at build time.
type Bounded struct {
	mu   sync.Mutex
	buf  bytes.Buffer
	cap  int
	seen int64 // total bytes offered, capped or not
}

func newBounded(cap int) *Bounded { return &Bounded{cap: cap} }

// Add offers bytes to the stage head. Concurrent writers (a stream's SSE
// callback and a JSON handler returning early) append under one lock.
func (b *Bounded) Add(p []byte) {
	if b == nil || len(p) == 0 {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.seen += int64(len(p))
	room := b.cap - b.buf.Len()
	if room <= 0 {
		return
	}
	if len(p) > room {
		p = p[:room]
	}
	b.buf.Write(p)
}

// Len reports the bytes currently held in the head.
func (b *Bounded) Len() int {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Len()
}

// Seen reports every byte offered, including the dropped tail. It is what the
// truncation marker quotes so the drawer can say how big the lost body was.
func (b *Bounded) Seen() int64 {
	if b == nil {
		return 0
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.seen
}

// Bytes returns a snapshot of the head.
func (b *Bounded) Bytes() []byte {
	if b == nil {
		return nil
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]byte, b.buf.Len())
	copy(out, b.buf.Bytes())
	return out
}

// Holder carries one request's captured surfaces through the context until
// finalize. It is created only when capture is enabled, so a deployment with
// capture off pays one settings read per request and nothing else.
type Holder struct {
	Cfg      Config
	MaxBytes int

	mu               sync.Mutex
	request          *Bounded
	providerRequest  *Bounded
	providerResponse *Bounded
	clientResponse   *Bounded
}

// BeginContext stores a holder in ctx (mirror of translator.WithUsageCapture:
// the collector travels with the request; finalize reads it back).
func BeginContext(ctx context.Context, h *Holder) context.Context {
	return context.WithValue(ctx, holderKey{}, h)
}

type holderKey struct{}

// FromContext returns the request's holder, or nil when capture is off.
func FromContext(ctx context.Context) *Holder {
	if ctx == nil {
		return nil
	}
	h, _ := ctx.Value(holderKey{}).(*Holder)
	return h
}

// NewHolder builds the per-request collector for mode. Only mode=full arms the
// body stages; metadata arms the provider-request stage alone.
func NewHolder(cfg Config) *Holder {
	maxBytes := clampCaptureBytes(cfg.Depth.MaxBytes())
	// The depth contract is a COMBINED per-request budget. Per-stage buffers
	// each sized at the full budget let one request hold 4× the cap in memory
	// before Build trims it; stage caps share the budget instead (any unused
	// share simply goes unused), keeping the promise without a second copy.
	stageCap := maxBytes / 4
	if stageCap < 16<<10 {
		stageCap = 16 << 10
	}
	h := &Holder{Cfg: cfg, MaxBytes: maxBytes}
	switch cfg.Mode {
	case ModeFull:
		h.request = newBounded(stageCap)
		h.providerRequest = newBounded(stageCap)
		h.providerResponse = newBounded(stageCap)
		h.clientResponse = newBounded(stageCap)
	case ModeMetadata:
		h.providerRequest = newBounded(stageCap)
	}
	return h
}

// clampCaptureBytes bounds the operator-side depth. The hard ceiling keeps one
// frame from holding a multiple of the small box's memory budget even when a
// Depth value was corrupted into something larger.
func clampCaptureBytes(n int) int {
	const maxCaptureBytes = 16 << 20
	if n <= 0 {
		return DepthMinimum.MaxBytes()
	}
	if n > maxCaptureBytes {
		return maxCaptureBytes
	}
	return n
}

// Add offers bytes for one stage. A nil holder drops the bytes on the floor —
// every call site stays allocation-free when capture is off.
func (h *Holder) Add(stage int, p []byte) {
	if h == nil || len(p) == 0 {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	switch stage {
	case StageRequest:
		h.request.Add(p)
	case StageProviderRequest:
		h.providerRequest.Add(p)
	case StageProviderResponse:
		h.providerResponse.Add(p)
	case StageClientResponse:
		h.clientResponse.Add(p)
	}
}

// SetRequest installs the raw client body as a stage. The handler already
// holds those bytes, so finalize hands them over instead of the call sites
// re-copying them.
func (h *Holder) SetRequest(p []byte) {
	if h == nil || len(p) == 0 {
		return
	}
	h.Add(StageRequest, p)
}

// ResetStages clears the forwarding stages but keeps the client request: one
// request can retry across several accounts, and each attempt's bodies must
// not bleed into the next attempt's frame. Called at the top of a forward
// attempt, so the holder always reflects the attempt its row describes.
func (h *Holder) ResetStages() {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	stageCap := h.MaxBytes / 4
	if stageCap < 16<<10 {
		stageCap = 16 << 10
	}
	// Every forwarding stage starts over per attempt — including the
	// response stages, which used to be set to nil and never re-armed: Add on
	// a nil buffer is a no-op, so the successful attempt's response (and the
	// failure rows' upstream body) were silently dropped.
	if h.Cfg.Mode == ModeFull {
		h.providerRequest = newBounded(stageCap)
		h.providerResponse = newBounded(stageCap)
		h.clientResponse = newBounded(stageCap)
	} else if h.Cfg.Mode == ModeMetadata {
		h.providerRequest = newBounded(stageCap)
	}
}

// stagesSnapshot returns the bounded buffers that exist and hold bytes.
func (h *Holder) stagesSnapshot() map[int]*Bounded {
	h.mu.Lock()
	defer h.mu.Unlock()
	out := make(map[int]*Bounded, 4)
	for stage, b := range map[int]*Bounded{
		StageRequest:          h.request,
		StageProviderRequest:  h.providerRequest,
		StageProviderResponse: h.providerResponse,
		StageClientResponse:   h.clientResponse,
	} {
		if b != nil && b.Len() > 0 {
			out[stage] = b
		}
	}
	return out
}
