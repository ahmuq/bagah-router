package db

import (
	"context"
	"path/filepath"
	"testing"
)

// GetModelTPSSince turns measured request rows into a per-model generation
// rate. The cases that decide whether the number is honest: rate measured over
// the streamed part (total − TTFT), a turn with no TTFT, a turn with no
// duration, a failed turn excluded, and the per-provider key alongside the
// model-wide one.
func TestGetModelTPSSince(t *testing.T) {
	database, err := OpenDatabase(filepath.Join(t.TempDir(), "tps.sqlite"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	defer func() { _ = database.Close() }()
	if err := EnsureCoreSchema(database); err != nil {
		t.Fatalf("schema: %v", err)
	}

	seed := func(id, provider, model, status, payload string) {
		t.Helper()
		if _, err := database.Exec(
			`INSERT INTO requestDetails (id, timestamp, provider, model, connectionId, status, data)
			 VALUES (?, '2026-11-10T01:00:00Z', ?, ?, 'conn-1', ?, ?)`,
			id, provider, model, status, payload,
		); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}

	// 100 completion tokens over 2000 ms total − 1000 ms TTFT = 1000 ms of
	// generation → 100 tok/s.
	seed("r1", "ag", "fast-model", "success",
		`{"latency":{"ttft":1000,"total":2000},"tokens":{"completion_tokens":100}}`)
	// Same model, no TTFT: the full 1000 ms is all the data there is.
	seed("r2", "ag", "fast-model", "success",
		`{"latency":{"total":1000},"tokens":{"completion_tokens":50}}`)
	// A failed turn is not throughput.
	seed("r3", "ag", "fast-model", "error",
		`{"latency":{"total":50},"tokens":{"completion_tokens":9999}}`)
	// No duration: contributes nothing rather than dividing by zero.
	seed("r4", "ag", "untimed", "success", `{"tokens":{"completion_tokens":10}}`)
	// Another provider, so the model-wide key and the pair keys differ.
	seed("r5", "oc", "fast-model", "success",
		`{"latency":{"total":500},"tokens":{"output_tokens":100}}`)

	repo := NewRepo(database)
	got, err := repo.GetModelTPSSince(context.Background(), "")
	if err != nil {
		t.Fatalf("GetModelTPSSince: %v", err)
	}

	// Model-wide: (100+50+100) tokens over (1000+1000+500) ms = 100 tok/s.
	if tps := got["fast-model"]; tps != 100 {
		t.Errorf("fast-model = %v tok/s, want 100", tps)
	}
	// Per provider: ag = 150 tokens over 2000 ms = 75; oc = 100 over 500 = 200.
	if tps := got["fast-model (ag)"]; tps != 75 {
		t.Errorf("fast-model (ag) = %v tok/s, want 75", tps)
	}
	if tps := got["fast-model (oc)"]; tps != 200 {
		t.Errorf("fast-model (oc) = %v tok/s, want 200", tps)
	}
	if _, ok := got["untimed"]; ok {
		t.Error("a model with no measured duration must not report a rate")
	}

	// A cutoff after the seeded rows leaves the map empty instead of returning
	// stale numbers.
	future, err := repo.GetModelTPSSince(context.Background(), "2026-11-11T00:00:00.000Z")
	if err != nil {
		t.Fatalf("GetModelTPSSince with cutoff: %v", err)
	}
	if len(future) != 0 {
		t.Errorf("rows before the cutoff leaked: %v", future)
	}
}
