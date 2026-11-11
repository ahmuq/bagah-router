package handlers

import (
	"testing"

	"9router/proxy/internal/db"
)

// The breakdown's Avg Speed column is only honest if it comes from measured
// rows: a turn with no duration must hide the figure, and the number the
// handler publishes is the ledger fold, not a per-request guess.
func TestUsageStats_PublishesModelAvgTps(t *testing.T) {
	resetUsageWindowCache()
	t.Cleanup(resetUsageWindowCache)

	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)

	// The model must appear in byModel, which is folded from the ledger.
	if err := repo.InsertUsageHistory("openai", "gpt-4o", "c1", "sk-1", "/v1/chat/completions", 10, 100, 0.01, "success", 110, "{}", "{}"); err != nil {
		t.Fatalf("insert usage history: %v", err)
	}
	// 100 completion tokens over 2000 ms total − 1000 ms TTFT = 1000 ms of
	// generation → 100 tok/s.
	if err := repo.InsertRequestDetail("tps-1", "openai", "gpt-4o", "c1", "success",
		`{"latency":{"ttft":1000,"total":2000},"tokens":{"completion_tokens":100}}`); err != nil {
		t.Fatalf("insert request detail: %v", err)
	}
	// A failed turn must not raise the average.
	if err := repo.InsertRequestDetail("tps-2", "openai", "gpt-4o", "c1", "error",
		`{"latency":{"total":10},"tokens":{"completion_tokens":100000}}`); err != nil {
		t.Fatalf("insert failed detail: %v", err)
	}

	got := usageStatsBody(t, repo, "24h")
	item, ok := got.ByModel["gpt-4o (openai)"]
	if !ok {
		t.Fatalf("byModel missing gpt-4o (openai): %v", got.ByModel)
	}
	if item.AvgTps == nil {
		t.Fatal("AvgTps is nil for a window with a timed success")
	}
	if *item.AvgTps != 100 {
		t.Errorf("AvgTps = %v, want 100", *item.AvgTps)
	}
}

// A window whose rows carry no measured duration must leave the field absent,
// so the table prints a dash instead of claiming zero throughput.
func TestUsageStats_NoAvgTpsWithoutTimedRows(t *testing.T) {
	resetUsageWindowCache()
	t.Cleanup(resetUsageWindowCache)

	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)

	if err := repo.InsertUsageHistory("openai", "gpt-4o", "c1", "sk-1", "/v1/chat/completions", 10, 100, 0.01, "success", 110, "{}", "{}"); err != nil {
		t.Fatalf("insert usage history: %v", err)
	}

	got := usageStatsBody(t, repo, "24h")
	item, ok := got.ByModel["gpt-4o (openai)"]
	if !ok {
		t.Fatalf("byModel missing gpt-4o (openai): %v", got.ByModel)
	}
	if item.AvgTps != nil {
		t.Errorf("AvgTps = %v, want nil when no request measured a duration", *item.AvgTps)
	}
}
