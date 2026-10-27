package chat

import (
	"context"
	"testing"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/payloadcapture"
)

// TestCaptureSettingsDriveFrames pins the chain the Usage drawer depends on:
// the stored settings decide whether a holder exists, the holder's stages are
// what a frame keeps, and finalize writes both the frame and its reference row
// under the request id the drawer reads.
//
// It exists because every link in that chain is silent when broken: capture
// off is indistinguishable from capture broken (four empty panels), and the
// settings keys are not type-checked anywhere — a renamed key would simply
// never enable anything.
func TestCaptureSettingsDriveFrames(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if err := db.EnsureTelemetryPayloads(database); err != nil {
		t.Fatalf("ensure telemetryPayloads: %v", err)
	}
	repo := db.NewRepo(database)
	handler := NewChatHandler(repo)
	body := []byte(`{"model":"deepseek-chat","messages":[{"role":"user","content":"hello"}],"reasoning_effort":"high"}`)

	t.Run("capture off stores nothing and says so", func(t *testing.T) {
		payloadcapture.SetDefault(payloadcapture.NewStore(t.TempDir()))
		ctx := handler.beginCapture(context.Background(), body)
		if payloadcapture.FromContext(ctx) != nil {
			t.Fatal("holder planted while capture is off")
		}
		summary, state := handler.finalizeCapture(ctx, "req-off", nil, nil)
		if state != string(payloadcapture.StateSkippedModeNone) {
			t.Fatalf("state = %q, want skipped_mode_none", state)
		}
		if summary["stages"] != 0 {
			t.Errorf("summary stages = %v, want 0", summary["stages"])
		}
	})

	t.Run("full mode writes a frame the drawer can read back", func(t *testing.T) {
		if err := repo.UpdateSettingsRaw(map[string]any{
			"payloadCaptureMode":             "full",
			"payloadCaptureDepth":            "minimum",
			"payloadCaptureRetentionMinutes": 60,
		}); err != nil {
			t.Fatalf("write settings: %v", err)
		}
		cfg := handler.resolveCapture()
		if !cfg.Enabled() || cfg.Mode != payloadcapture.ModeFull {
			t.Fatalf("resolveCapture = %+v, want full mode", cfg)
		}

		store := payloadcapture.NewStore(t.TempDir())
		store.Start(context.Background())
		defer store.Close()
		payloadcapture.SetDefault(store)

		ctx := handler.beginCapture(context.Background(), body)
		holder := payloadcapture.FromContext(ctx)
		if holder == nil {
			t.Fatal("no holder planted with capture on")
		}
		holder.Add(payloadcapture.StageProviderRequest, []byte(`{"model":"deepseek-chat","stream":true}`))
		holder.Add(payloadcapture.StageProviderResponse, []byte(`{"choices":[{"delta":{"content":"hi"}}]}`))

		summary, state := handler.finalizeCapture(ctx, "req-on", []byte(`{"choices":[{"message":{"content":"hi"}}]}`), nil)
		if state != string(payloadcapture.StateCaptured) {
			t.Fatalf("state = %q, want captured", state)
		}
		stages, _ := summary["stages"].(int)
		if stages&(payloadcapture.StageRequest|payloadcapture.StageProviderRequest|payloadcapture.StageProviderResponse|payloadcapture.StageClientResponse) !=
			payloadcapture.StageRequest|payloadcapture.StageProviderRequest|payloadcapture.StageProviderResponse|payloadcapture.StageClientResponse {
			t.Fatalf("stages = %d, want all four bits", stages)
		}

		// The reference row is written by the store's worker, so poll briefly.
		var row *db.TelemetryPayloadRow
		deadline := time.Now().Add(3 * time.Second)
		for time.Now().Before(deadline) {
			got, err := repo.GetLatestTelemetryPayloadByRequest(context.Background(), "req-on")
			if err != nil {
				t.Fatalf("read reference: %v", err)
			}
			if got != nil {
				row = got
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if row == nil {
			t.Fatal("no reference row written for the captured request")
		}
		frame, err := store.Read(payloadcapture.FrameReference{
			Storage: row.Storage, File: row.File, Offset: row.Offset,
			Length: row.Length, Checksum: row.Checksum, Version: row.Version,
		})
		if err != nil {
			t.Fatalf("read frame back: %v", err)
		}
		if len(frame.RequestBody) == 0 || len(frame.ProviderRequestBody) == 0 ||
			len(frame.ProviderResponseBody) == 0 || len(frame.ClientResponseBody) == 0 {
			t.Fatalf("frame lost bodies: req=%q provReq=%q provResp=%q clientResp=%q",
				frame.RequestBody, frame.ProviderRequestBody, frame.ProviderResponseBody, frame.ClientResponseBody)
		}
	})
}
