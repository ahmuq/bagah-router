package chat

import (
	"context"
	"sync/atomic"
	"time"

	"9router/proxy/internal/middleware"
)

// The per-request clock the usage rows split into "resolve" (gateway-side time
// before the first upstream dispatch began) and "provider" (the rest). Both
// halves travel through the context: the request handlers plant the start
// (stamped by the logging middleware), and the first forward attempt stamps
// the dispatch moment. Nothing here mutates shared state — the holder lives
// and dies with the request's context.
//
// Kept in one tiny file because the same distinction feeds three writers
// (success rows, failure rows, and the latency summary) and three readers
// would otherwise invent three conventions.

type dispatchClock struct {
	// dispatch is the wall-clock of the first forward attempt's entry, set
	// exactly once (the first attempt is the resolve boundary; retries after
	// failures are provider time, not resolution time).
	dispatch atomic.Int64 // unix nanos, 0 = unset
}

type dispatchClockKey struct{}

// withDispatchClock plants the mutable clock in the context.
func withDispatchClock(ctx context.Context) context.Context {
	return context.WithValue(ctx, dispatchClockKey{}, &dispatchClock{})
}

// markFirstDispatch records when the first upstream dispatch began. Needs
// requestStart from the same context to answer the resolve duration the row
// wants; the clock is what the forward lane stamps.
func markFirstDispatch(ctx context.Context) {
	clock, _ := ctx.Value(dispatchClockKey{}).(*dispatchClock)
	if clock == nil {
		return
	}
	clock.dispatch.CompareAndSwap(0, time.Now().UnixNano())
}

// resolveMs returns gateway-side resolve time: first dispatch minus request
// arrival. Zero means unknown — a lane without the logger's t0 (a test, or a
// bypass route) reports no resolve rather than a made-up number.
func resolveMs(ctx context.Context) int64 {
	clock, _ := ctx.Value(dispatchClockKey{}).(*dispatchClock)
	if clock == nil || clock.dispatch.Load() == 0 {
		return 0
	}
	requestStart := middleware.RequestStartFromContext(ctx)
	if requestStart.IsZero() {
		return 0
	}
	dispatch := time.Unix(0, clock.dispatch.Load())
	if !dispatch.After(requestStart) {
		return 0
	}
	return dispatch.Sub(requestStart).Milliseconds()
}
