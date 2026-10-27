package payloadcapture

import (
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
	// No Start: the queue fills to its bound, then writes must report the
	// backlog as the reason instead of blocking or panicking.
	var lastState CaptureState
	for i := 0; i < MaxBacklogItems+8; i++ {
		res := store.Write(&Frame{RequestID: "r"}, time.Now().Add(time.Hour), nil)
		if !res.Accepted {
			lastState = res.State
		}
	}
	if lastState != StateFailedBacklog {
		t.Fatalf("last rejection state = %q, want failed_backlog", lastState)
	}
}
