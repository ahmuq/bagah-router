package handlers

import (
	json "encoding/json/v2"
	"testing"
	"time"

	"9router/proxy/internal/db"
)

// The dashboard's success rate has one demanding property: it must describe the
// window it is printed beside. A rate that divided a window's successes by a
// lifetime's failures would read plausibly and be wrong, so every case here
// stages rows on both sides of the cutoff and, where two sources can report the
// same failure, checks it is counted once.

// seedFailedHistoryAt writes one failed usageHistory row at a chosen instant.
func seedFailedHistoryAt(t *testing.T, repo *db.Repo, at time.Time) {
	t.Helper()
	_, err := repo.RawDB().Exec(
		`INSERT INTO usageHistory (timestamp, provider, model, connectionId, apiKey, endpoint, promptTokens, completionTokens, cost, status, tokens)
		 VALUES (?, 'openai', 'gpt-4o', 'conn-1', 'sk-aaaa1111', '/v1/chat/completions', 0, 0, 0, 'error', '{}')`,
		at.UTC().Format(time.RFC3339))
	if err != nil {
		t.Fatalf("seed failed usageHistory: %v", err)
	}
}

func TestUsageStats_CalculatesSuccessRate(t *testing.T) {
	resetUsageWindowCache()
	t.Cleanup(resetUsageWindowCache)

	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)

	// Three billed successes plus one failure only the detail ring knows about.
	for range 3 {
		if err := repo.InsertUsageHistory("openai", "gpt-4o", "c1", "sk-1", "/v1/chat/completions", 10, 10, 0.01, "success", 20, "{}", "{}"); err != nil {
			t.Fatalf("insert success: %v", err)
		}
	}
	if err := repo.InsertRequestDetail("req-err-1", "openai", "gpt-4o", "c1", "error", "{}"); err != nil {
		t.Fatalf("insert error: %v", err)
	}

	got := usageStatsBody(t, repo, "24h")
	if got.TotalRequests != 4 {
		t.Errorf("TotalRequests = %d, want 4 (3 successes + 1 failure)", got.TotalRequests)
	}
	if got.TotalErrors != 1 {
		t.Errorf("TotalErrors = %d, want 1", got.TotalErrors)
	}
	if got.SuccessRate == nil || *got.SuccessRate != 75 {
		t.Errorf("SuccessRate = %v, want 75", got.SuccessRate)
	}
}

// No traffic is neither a perfect nor a broken gateway: the rate must be
// absent, so the card can print a dash instead of inventing 0% or 100%.
func TestUsageStats_SuccessRateNilWithoutRequests(t *testing.T) {
	resetUsageWindowCache()
	t.Cleanup(resetUsageWindowCache)

	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)

	got := usageStatsBody(t, repo, "24h")
	if got.TotalRequests != 0 || got.TotalErrors != 0 {
		t.Fatalf("empty window: requests=%d errors=%d, want 0/0", got.TotalRequests, got.TotalErrors)
	}
	if got.SuccessRate != nil {
		t.Errorf("SuccessRate = %v on an empty window, want nil", *got.SuccessRate)
	}
}

// A failure outside the window is not evidence about the window. Both sources
// (the ledger and the detail ring) have to apply the cutoff.
func TestUsageStats_SuccessRateIgnoresErrorsOutsideWindow(t *testing.T) {
	resetUsageWindowCache()
	t.Cleanup(resetUsageWindowCache)

	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)

	now := time.Now().UTC()
	seedHistoryAt(t, repo, now.Add(-time.Hour), "openai", "gpt-4o", "conn-1", "sk-aaaa1111", 10, 5, 0.01, 0)
	seedFailedHistoryAt(t, repo, now.Add(-48*time.Hour))
	if err := repo.InsertRequestDetail("req-old", "openai", "gpt-4o", "conn-1", "error", "{}"); err != nil {
		t.Fatalf("insert old error: %v", err)
	}
	if _, err := repo.RawDB().Exec(
		`UPDATE requestDetails SET timestamp = ? WHERE id = ?`,
		now.Add(-48*time.Hour).UTC().Format("2006-01-02T15:04:05.000Z"), "req-old"); err != nil {
		t.Fatalf("age requestDetails row: %v", err)
	}

	got := usageStatsBody(t, repo, "24h")
	if got.TotalRequests != 1 {
		t.Errorf("TotalRequests = %d, want 1: an out-of-window request leaked in", got.TotalRequests)
	}
	if got.TotalErrors != 0 {
		t.Errorf("TotalErrors = %d, want 0: an out-of-window failure leaked in", got.TotalErrors)
	}
	if got.SuccessRate == nil || *got.SuccessRate != 100 {
		t.Errorf("SuccessRate = %v, want 100", got.SuccessRate)
	}
}

// A failure is written to both the ledger and the detail ring. Reading both and
// adding them would report two failures for one request.
func TestUsageStats_LedgerFailureAndDetailRowCountOnce(t *testing.T) {
	resetUsageWindowCache()
	t.Cleanup(resetUsageWindowCache)

	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)

	seedHistoryAt(t, repo, time.Now().UTC().Add(-time.Hour), "openai", "gpt-4o", "conn-1", "sk-aaaa1111", 10, 5, 0.01, 0)
	seedFailedHistoryAt(t, repo, time.Now().UTC().Add(-30*time.Minute))
	if err := repo.InsertRequestDetail("req-err", "openai", "gpt-4o", "conn-1", "error", "{}"); err != nil {
		t.Fatalf("insert error detail: %v", err)
	}

	got := usageStatsBody(t, repo, "24h")
	if got.TotalRequests != 2 {
		t.Errorf("TotalRequests = %d, want 2 (the failure counted once)", got.TotalRequests)
	}
	if got.TotalErrors != 1 {
		t.Errorf("TotalErrors = %d, want 1 (the failure counted once)", got.TotalErrors)
	}
	if got.SuccessRate == nil || *got.SuccessRate != 50 {
		t.Errorf("SuccessRate = %v, want 50", got.SuccessRate)
	}
}

// Whole-day windows read the daily rollup, which cannot be re-derived from the
// retention-bounded detail ring, so the rate must come from the rollup's own
// requests/errors pair.
func TestUsageStats_DailyWindowSuccessRateUsesRollupErrors(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)

	dateKey := time.Now().UTC().Format("2006-01-02")
	if err := repo.UpsertUsageDaily(dateKey, `{"requests":4,"errors":1,"byProvider":{"openai":{"requests":4,"errors":1,"promptTokens":10}}}`); err != nil {
		t.Fatalf("seed usageDaily: %v", err)
	}

	got := usageStatsBody(t, repo, "7d")
	if got.TotalRequests != 4 {
		t.Errorf("TotalRequests = %d, want 4", got.TotalRequests)
	}
	if got.TotalErrors != 1 {
		t.Errorf("TotalErrors = %d, want 1", got.TotalErrors)
	}
	if got.SuccessRate == nil || *got.SuccessRate != 75 {
		t.Errorf("SuccessRate = %v, want 75", got.SuccessRate)
	}
}

// The Details lifetime card reads the daily rollup, which is the only source
// that survives the detail ring's retention, so the same "no traffic means no
// rate" rule applies there.
func TestDashboardDailyLifetimeSuccessRate(t *testing.T) {
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	day := func(date string, requests, errors int64) db.UsageDailyRow {
		payload, err := json.Marshal(map[string]any{"requests": requests, "errors": errors})
		if err != nil {
			t.Fatalf("encode day %s: %v", date, err)
		}
		return db.UsageDailyRow{DateKey: date, Data: string(payload)}
	}

	tests := []struct {
		name string
		rows []db.UsageDailyRow
		want *float64
	}{
		{
			name: "one failure among fifteen requests",
			rows: []db.UsageDailyRow{
				day("2026-10-17", 10, 1),
				day("2026-10-16", 5, 0),
			},
			want: func() *float64 { v := 93.3; return &v }(),
		},
		{
			name: "no recorded day",
			rows: nil,
			want: nil,
		},
		{
			name: "a day with no request",
			rows: []db.UsageDailyRow{day("2026-10-17", 0, 0)},
			want: nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, lifetime := dashboardDaily(tt.rows, now)
			switch {
			case tt.want == nil && lifetime.SuccessRate != nil:
				t.Fatalf("SuccessRate = %v, want nil", *lifetime.SuccessRate)
			case tt.want != nil && lifetime.SuccessRate == nil:
				t.Fatalf("SuccessRate = nil, want %v", *tt.want)
			case tt.want != nil && *lifetime.SuccessRate != *tt.want:
				t.Fatalf("SuccessRate = %v, want %v", *lifetime.SuccessRate, *tt.want)
			}
		})
	}
}
