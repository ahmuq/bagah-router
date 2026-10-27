package payloadcapture

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestBuildBudgetDropsInDrawerOrder(t *testing.T) {
	t.Run("small bodies all kept", func(t *testing.T) {
		holder := NewHolder(Config{Mode: ModeFull, Depth: DepthMinimum, Retention: time.Hour})
		holder.Add(StageRequest, []byte(`{"a":1}`))
		holder.Add(StageProviderRequest, []byte(`{"b":2}`))
		frame := Build(BuildInput{Holder: holder}, holder.MaxBytes)
		if frame.Stages != StageRequest|StageProviderRequest {
			t.Fatalf("stages = %d, want %d", frame.Stages, StageRequest|StageProviderRequest)
		}
		if len(frame.RequestBody) == 0 || len(frame.ProviderRequestBody) == 0 {
			t.Fatalf("bodies lost: req=%q provReq=%q", frame.RequestBody, frame.ProviderRequestBody)
		}
	})

	t.Run("oversized body replaced by marker quoting original size", func(t *testing.T) {
		holder := NewHolder(Config{Mode: ModeFull, Depth: DepthMinimum, Retention: time.Hour})
		big := []byte(`{"k":"` + strings.Repeat("x", 128*1024) + `"}`)
		holder.Add(StageRequest, big)
		holder.Add(StageProviderRequest, []byte(`{"small":true}`))
		frame := Build(BuildInput{Holder: holder}, holder.MaxBytes)
		if frame.Stages&StageRequest != 0 {
			t.Fatalf("oversized request must not count as a captured stage, stages=%d", frame.Stages)
		}
		if frame.Stages&StageProviderRequest == 0 {
			t.Fatalf("small provider request must survive, stages=%d", frame.Stages)
		}
		if len(frame.RequestBody) == 0 {
			t.Fatalf("marker missing on the dropped surface")
		}
		var marker truncationMarker
		if err := json.Unmarshal(frame.RequestBody, &marker); err != nil {
			t.Fatalf("marker unmarshal: %v", err)
		}
		if !marker.Truncated || marker.OriginalBytes != int64(len(big)) {
			t.Fatalf("marker = %+v, want truncated with original size %d", marker, len(big))
		}
	})

	t.Run("signals count tool calls and images", func(t *testing.T) {
		holder := NewHolder(Config{Mode: ModeFull, Depth: DepthMinimum, Retention: time.Hour})
		holder.Add(StageRequest, []byte(`{"messages":[{"role":"user","content":"hi"},{"type":"image","url":"x"}],"tool_calls":[{},{},{},{}]}`))
		frame := Build(BuildInput{Holder: holder}, holder.MaxBytes)
		if frame.Signals.ToolCalls != 4 {
			t.Fatalf("toolCalls = %d, want 4", frame.Signals.ToolCalls)
		}
		if frame.Signals.Images != 1 {
			t.Fatalf("images = %d, want 1", frame.Signals.Images)
		}
	})
}

func TestEffortFromTokens(t *testing.T) {
	t.Run("table", func(t *testing.T) {
		tests := []struct {
			budget int
			want   string
		}{
			{-1, "none"},
			{0, "none"},
			{1024, "low"},
			{2048, "low"},
			{4096, "medium"},
			{8192, "medium"},
			{16384, "high"},
			{32768, "high"},
			{65536, "max"},
		}
		for _, tt := range tests {
			if got := EffortFromTokens(tt.budget); got != tt.want {
				t.Errorf("EffortFromTokens(%d) = %q, want %q", tt.budget, got, tt.want)
			}
		}
	})
}

func TestStoreWriteReadPrune(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	ctx := t.Context()
	store.Start(ctx)
	defer store.Close()

	holder := NewHolder(Config{Mode: ModeFull, Depth: DepthMinimum, Retention: time.Hour})
	holder.Add(StageRequest, []byte(`{"prompt":"hello"}`))
	expires := time.Now().UTC().Add(2 * time.Hour)
	frame := Build(BuildInput{
		RequestID:          "req-test-1",
		CapturedAt:         time.Now().UTC(),
		ExpiresAt:          expires,
		Holder:             holder,
		ClientResponseBody: []byte(`{"answer":"world"}`),
	}, holder.MaxBytes)

	refCh := make(chan *FrameReference, 1)
	errCh := make(chan error, 1)
	res := store.Write(frame, expires, func(ref *FrameReference, err error) {
		refCh <- ref
		errCh <- err
	})
	if !res.Accepted || res.State != "" {
		t.Fatalf("write not accepted: %+v", res)
	}
	select {
	case ref := <-refCh:
		if ref == nil || ref.File == "" {
			t.Fatalf("reference incomplete: %+v", ref)
		}
		<-errCh
		got, err := store.Read(FrameReference{
			Storage: ref.Storage, File: ref.File, Offset: ref.Offset,
			Length: ref.Length, Checksum: ref.Checksum, Version: ref.Version,
		})
		if err != nil {
			t.Fatalf("read back: %v", err)
		}
		if got.RequestID != "req-test-1" {
			t.Fatalf("request id = %q, want req-test-1", got.RequestID)
		}
		if string(got.RequestBody) != `{"prompt":"hello"}` {
			t.Fatalf("request body = %s", got.RequestBody)
		}
		if got.Stages&(StageRequest|StageClientResponse) == 0 {
			t.Fatalf("stages = %d, want request+client bits", got.Stages)
		}
	case err := <-errCh:
		t.Fatalf("frame write failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatalf("writer never drained the frame")
	}

	t.Run("prune keeps live frames", func(t *testing.T) {
		if store.PruneFiles(time.Now(), time.Now()) != 0 {
			t.Fatalf("live frame file was pruned")
		}
		if _, err := os.Stat(filepath.Join(dir, refFileName(t, dir))); err == nil {
			// fine — the file may have a rotated name
		}
	})
}

func refFileName(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) == 0 {
		t.Fatalf("no frame files on disk: %v", err)
	}
	return entries[0].Name()
}

func TestStoreBacklogRejectsWhenFull(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	// Writes are best-effort: the store's worker may drain the queue between
	// attempts (Write starts it on first acceptance), so the contract to pin
	// is "a full queue rejects with failed_backlog", not "the last write
	// fails". Asserting the last write made this test a scheduling coin flip.
	sawBacklog := false
	for i := 0; i < MaxBacklogItems*4; i++ {
		res := store.Write(&Frame{RequestID: "r"}, time.Now().Add(time.Hour), nil)
		if !res.Accepted {
			if res.State != StateFailedBacklog {
				t.Fatalf("rejection state = %q, want failed_backlog", res.State)
			}
			sawBacklog = true
		}
	}
	if !sawBacklog {
		t.Fatalf("no write was ever rejected: the backlog bound never bound")
	}
	store.Close()
}

// TestMetadataModeKeepsOnlyProviderLine pins the metadata contract: the
// operator asked for "what was dispatched", not the conversation — the client
// body must be dropped even though the handler handed it over.
func TestMetadataModeKeepsOnlyProviderLine(t *testing.T) {
	holder := NewHolder(Config{Mode: ModeMetadata, Depth: DepthMinimum, Retention: time.Hour})
	holder.Add(StageRequest, []byte(`{"prompt":"secret conversation"}`))
	holder.Add(StageProviderRequest, []byte(`{"model":"m","stream":true}`))
	holder.Add(StageProviderResponse, []byte(`{"choices":[]}`))
	holder.Add(StageClientResponse, []byte(`{"choices":[]}`))
	frame := Build(BuildInput{Holder: holder}, holder.MaxBytes)
	if frame.RequestBody != nil {
		t.Errorf("metadata mode kept the client body: %s", frame.RequestBody)
	}
	if len(frame.ProviderRequestBody) == 0 {
		t.Errorf("metadata mode dropped the provider request line")
	}
	if frame.Stages != StageProviderRequest {
		t.Errorf("stages = %d, want only the provider-request bit", frame.Stages)
	}
}

// TestRetentionBounds pins fail-closed clamping: a nonsense window falls back
// to the default (never "keep forever"), and an absurd one caps at a week.
func TestRetentionBounds(t *testing.T) {
	tests := []struct {
		in   time.Duration
		want time.Duration
	}{
		{0, DefaultRetention},
		{-time.Minute, DefaultRetention},
		{30 * time.Second, DefaultRetention},
		{time.Hour, time.Hour},
		{30 * 24 * time.Hour, MaxRetention},
	}
	for _, tt := range tests {
		if got := ClampRetention(tt.in); got != tt.want {
			t.Errorf("ClampRetention(%s) = %s, want %s", tt.in, got, tt.want)
		}
	}
}

// TestStreamingFramePersists pins the path that used to store NOTHING: an SSE
// response is not JSON, and json.Marshal refuses a RawMessage that is not —
// the frame write failed and full-mode capture silently recorded
// failed_write for every streaming request.
func TestStreamingFramePersists(t *testing.T) {
	dir := t.TempDir()
	store := NewStore(dir)
	store.Start(context.Background())
	defer store.Close()

	holder := NewHolder(Config{Mode: ModeFull, Depth: DepthMinimum, Retention: time.Hour})
	holder.Add(StageRequest, []byte(`{"model":"m","stream":true}`))
	holder.Add(StageProviderResponse, []byte("data: {\"choices\":[{\"delta\":{\"content\":\"hi\"}}]}\n\ndata: [DONE]\n\n"))
	holder.Add(StageClientResponse, []byte("event: message\ndata: {\"type\":\"content_block_delta\"}\n\n"))
	expires := time.Now().UTC().Add(time.Hour)
	frame := Build(BuildInput{
		RequestID:  "req-sse",
		CapturedAt: time.Now().UTC(),
		ExpiresAt:  expires,
		Holder:     holder,
	}, holder.MaxBytes)

	refCh := make(chan *FrameReference, 1)
	errCh := make(chan error, 1)
	res := store.Write(frame, expires, func(ref *FrameReference, err error) {
		refCh <- ref
		errCh <- err
	})
	if !res.Accepted {
		t.Fatalf("streaming frame rejected: state=%q", res.State)
	}
	select {
	case ref := <-refCh:
		if err := <-errCh; err != nil || ref == nil {
			t.Fatalf("frame write: ref=%v err=%v", ref, err)
		}
		got, err := store.Read(*ref)
		if err != nil {
			t.Fatalf("read back streaming frame: %v", err)
		}
		if len(got.ProviderResponseBody) == 0 || len(got.ClientResponseBody) == 0 {
			t.Fatalf("streaming bodies lost: provider=%q client=%q", got.ProviderResponseBody, got.ClientResponseBody)
		}
		// Stored as JSON strings; decoding them yields the original SSE text.
		var providerText string
		if err := json.Unmarshal(got.ProviderResponseBody, &providerText); err != nil {
			t.Fatalf("provider body is not a decodable string: %v (%s)", err, got.ProviderResponseBody)
		}
		if !strings.Contains(providerText, "data: [DONE]") {
			t.Errorf("provider body lost its tail: %q", providerText)
		}
	case err := <-errCh:
		t.Fatalf("frame write failed: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("writer never drained the frame")
	}
}
