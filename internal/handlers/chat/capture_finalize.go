package chat

import (
	"context"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/log"
	"9router/proxy/internal/payloadcapture"
)

// resolveCapture reads the stored settings into one request's decision. It
// mirrors the guardrails switch's policy: one indexed settings read per
// request, never cached beyond that, so flipping capture applies to the next
// request without a restart.
func (h *ChatHandler) resolveCapture() payloadcapture.Config {
	s, err := h.Repo.GetSettings()
	if err != nil || s == nil {
		return payloadcapture.Defaults()
	}
	cfg := payloadcapture.Config{
		Mode:      payloadcapture.ParseMode(s.PayloadCaptureMode),
		Depth:     payloadcapture.ParseDepth(s.PayloadCaptureDepth),
		Retention: payloadcapture.ClampRetention(time.Duration(s.PayloadCaptureRetentionMinutes) * time.Minute),
	}
	if !cfg.Enabled() {
		return payloadcapture.Defaults()
	}
	return cfg
}

// beginCapture resolves the settings decision and, when capture is on, plants
// the holder with the raw client body in the context. The wrapped ctx is what
// every later stage reads; callers chain it wherever they build their ctx.
func (h *ChatHandler) beginCapture(ctx context.Context, body []byte) context.Context {
	if h.Repo == nil {
		return ctx
	}
	cfg := h.resolveCapture()
	if !cfg.Enabled() {
		// A holder-less context is the capture-off signal the finalize path
		// reports as skipped_mode_none; the holder is never built.
		return ctx
	}
	if store := payloadcapture.Get(); store != nil {
		store.Start(context.Background())
	}
	holder := payloadcapture.NewHolder(cfg)
	if cfg.Mode == payloadcapture.ModeFull {
		holder.Add(payloadcapture.StageRequest, body)
	}
	return payloadcapture.BeginContext(ctx, holder)
}

// finalizeCapture builds the frame for the attempt that just ended and hands
// it to the store. The returned summary is what the requestDetail row attaches
// ({state, stages, expiresAt}), so the drawer can tell "nothing captured
// because capture is off" from "captured, panels below".
//
// Every path is best-effort: a capture failure is a log line and a state
// string, never an error the request would see.
func (h *ChatHandler) finalizeCapture(
	ctx context.Context,
	reqID string,
	clientResponse []byte,
	extraProviderResponse []byte,
) (map[string]any, string) {
	holder := payloadcapture.FromContext(ctx)
	if holder == nil {
		return map[string]any{
			"state":  string(payloadcapture.StateSkippedModeNone),
			"stages": 0,
		}, string(payloadcapture.StateSkippedModeNone)
	}
	expiresAt := time.Now().UTC().Add(holder.Cfg.Retention)

	// The forward lane for this attempt may not have been wired into the
	// holder (custom executors keep their own dispatch), so the caller's
	// upstream error body rides in as the provider stage instead of leaving
	// that panel permanently empty on the failure rows.
	if len(extraProviderResponse) > 0 {
		holder.Add(payloadcapture.StageProviderResponse, extraProviderResponse)
	}

	frame := payloadcapture.Build(payloadcapture.BuildInput{
		RequestID:          reqID,
		CapturedAt:         time.Now().UTC(),
		ExpiresAt:          expiresAt,
		Holder:             holder,
		ClientResponseBody: clientResponse,
	}, holder.MaxBytes)

	state := payloadcapture.StateCaptured
	if holder.Cfg.Mode == payloadcapture.ModeMetadata {
		state = payloadcapture.StateCapturedMetadata
	}

	if store := payloadcapture.Get(); store != nil {
		result := store.Write(frame, expiresAt, func(ref *payloadcapture.FrameReference, err error) {
			if err != nil || h.Repo == nil {
				// The writer already logged the frame failure; a skipped
				// reference row is the next sweep's business, not his.
				return
			}
			row := &db.TelemetryPayloadRow{
				RequestID:  frame.RequestID,
				CapturedAt: frame.CapturedAt,
				ExpiresAt:  frame.ExpiresAt,
				Storage:    ref.Storage,
				File:       ref.File,
				Offset:     ref.Offset,
				Length:     ref.Length,
				Checksum:   ref.Checksum,
				Version:    ref.Version,
				Stages:     frame.Stages,
			}
			if err := h.Repo.InsertTelemetryPayload(row); err != nil {
				log.Error("payloads", "reference insert failed", "request", frame.RequestID, "error", err)
			}
		})
		if result.State == payloadcapture.StateFailedBacklog {
			state = payloadcapture.StateFailedBacklog
		} else if !result.Accepted && result.State == payloadcapture.StateFailedWrite {
			state = payloadcapture.StateFailedWrite
		}
	} else {
		state = payloadcapture.StateFailedWrite
	}

	summary := map[string]any{
		"state":     string(state),
		"stages":    frame.Stages,
		"expiresAt": frame.ExpiresAt,
		"signals":   frame.Signals,
	}
	return summary, string(state)
}
