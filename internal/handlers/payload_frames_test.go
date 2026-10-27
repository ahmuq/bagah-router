package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/payloadcapture"
)

// TestPayloadFrameEndpoints pins the drawer's payload surface end to end:
// capture → reference row → GET read → attachment download, with unknown ids
// answering 404 rather than an empty 200.
func TestPayloadFrameEndpoints(t *testing.T) {
	conn, err := db.OpenDatabase(t.TempDir() + "/payloads.sqlite")
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.EnsureCoreSchema(conn); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	if err := db.EnsureTelemetryPayloads(conn); err != nil {
		t.Fatalf("ensure telemetryPayloads: %v", err)
	}
	repo := db.NewRepo(conn)

	store := payloadcapture.NewStore(t.TempDir())
	store.Start(context.Background())
	t.Cleanup(store.Close)
	payloadcapture.SetDefault(store)

	holder := payloadcapture.NewHolder(payloadcapture.Config{
		Mode: payloadcapture.ModeFull, Depth: payloadcapture.DepthMinimum, Retention: time.Hour,
	})
	holder.Add(payloadcapture.StageRequest, []byte(`{"prompt":"hello"}`))
	holder.Add(payloadcapture.StageProviderResponse, []byte(`{"choices":[]}`))
	expires := time.Now().UTC().Add(time.Hour)
	frame := payloadcapture.Build(payloadcapture.BuildInput{
		RequestID:          "req-frame-1",
		CapturedAt:         time.Now().UTC(),
		ExpiresAt:          expires,
		Holder:             holder,
		ClientResponseBody: []byte(`{"choices":[]}`),
	}, holder.MaxBytes)

	done := make(chan struct{})
	store.Write(frame, expires, func(ref *payloadcapture.FrameReference, err error) {
		defer close(done)
		if err != nil || ref == nil {
			return
		}
		_ = repo.InsertTelemetryPayload(&db.TelemetryPayloadRow{
			RequestID: "req-frame-1", CapturedAt: frame.CapturedAt, ExpiresAt: frame.ExpiresAt,
			Storage: ref.Storage, File: ref.File, Offset: ref.Offset,
			Length: ref.Length, Checksum: ref.Checksum, Version: ref.Version, Stages: frame.Stages,
		})
	})
	<-done

	t.Run("read returns the four surfaces", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/usage/request-details/req-frame-1/payload", nil)
		req.SetPathValue("id", "req-frame-1")
		rec := httptest.NewRecorder()
		HandleRequestPayload(repo).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Payload struct {
				RequestBody          json.RawMessage `json:"request_body"`
				ClientResponseBody   json.RawMessage `json:"client_response_body"`
				ProviderResponseBody json.RawMessage `json:"provider_response_body"`
			} `json:"payload"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if !strings.Contains(string(body.Payload.RequestBody), "hello") {
			t.Errorf("request body = %s", body.Payload.RequestBody)
		}
		if len(body.Payload.ClientResponseBody) == 0 || len(body.Payload.ProviderResponseBody) == 0 {
			t.Errorf("frame lost stages: client=%s provider=%s", body.Payload.ClientResponseBody, body.Payload.ProviderResponseBody)
		}
	})

	t.Run("download attaches the frame", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/usage/request-details/req-frame-1/payload/download", nil)
		req.SetPathValue("id", "req-frame-1")
		rec := httptest.NewRecorder()
		HandleRequestPayloadDownload(repo).ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		if cd := rec.Header().Get("Content-Disposition"); !strings.Contains(cd, "attachment") || !strings.Contains(cd, "req-frame-1") {
			t.Errorf("Content-Disposition = %q", cd)
		}
		if !json.Valid(rec.Body.Bytes()) {
			t.Errorf("download body is not JSON")
		}
	})

	t.Run("unknown id answers 404 with a state", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/usage/request-details/nope/payload", nil)
		req.SetPathValue("id", "nope")
		rec := httptest.NewRecorder()
		HandleRequestPayload(repo).ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404", rec.Code)
		}
	})

	t.Run("reclaim drops only expired references", func(t *testing.T) {
		past := time.Now().UTC().Add(-2 * time.Hour)
		if err := repo.InsertTelemetryPayload(&db.TelemetryPayloadRow{
			RequestID: "req-old", CapturedAt: past.Format(time.RFC3339),
			ExpiresAt: past.Format(time.RFC3339), Storage: "jsonl-file",
			File: "20000101-00-1.jsonl", Offset: 0, Length: 1, Checksum: "x", Version: 1,
		}); err != nil {
			t.Fatalf("insert expired: %v", err)
		}
		rec := httptest.NewRecorder()
		HandlePayloadReclaim(repo).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/payloads/reclaim", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("reclaim status = %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Rows     int64 `json:"rows"`
			LiveRows int64 `json:"liveRows"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode reclaim: %v", err)
		}
		if body.Rows < 1 {
			t.Errorf("reclaimed rows = %d, want at least the expired one", body.Rows)
		}
		if body.LiveRows != 1 {
			t.Errorf("live rows = %d, want the unexpired frame kept", body.LiveRows)
		}
	})
}
