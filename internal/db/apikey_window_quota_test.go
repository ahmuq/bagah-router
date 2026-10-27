package db

import (
	"testing"
	"time"

	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/models"
)

// TestApiKeyWindowQuotas pins the share-key window contract: the columns round
// trip, and WindowTokenUsage counts only the matched-form rows inside the
// window — matches tokenUsageSince's pairing of the raw key, its mask as the
// clientKey, and the window start being inclusive-exclusive in the right
// direction (>= start, so the charging turn itself counts).
func TestApiKeyWindowQuotas(t *testing.T) {
	// The full ephemeral schema (usageHistory included) — the repo fixture
	// above only guarantees the core tables.
	repo := openEphemeralSchemaDB(t)

	if err := repo.CreateApiKey("k-day", "sk-test-window-0001", "window key", "machine-1"); err != nil {
		t.Fatalf("CreateApiKey: %v", err)
	}
	stored, err := repo.GetApiKeyByID("k-day")
	if err != nil || stored == nil {
		t.Fatalf("read window key: %v (row %v)", err, stored)
	}
	row := *stored

	now := time.Now().UTC()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, time.UTC)

	ledger := func(ts, apiKey, clientKey string, prompt, completion int64) {
		if _, err := repo.db.Exec(
			`INSERT INTO usageHistory (timestamp, provider, model, connectionId, apiKey, clientKey, endpoint, promptTokens, completionTokens, cost, status, tokens, meta)
			 VALUES (?, 'test-provider', 'm', '', ?, ?, '/v1/chat/completions', ?, ?, 0, 'success', '{}', '{}')`,
			ts, apiKey, clientKey, prompt, completion,
		); err != nil {
			t.Fatalf("ledger insert: %v", err)
		}
	}
	mask := handlerutil.MaskAPIKey(row.Key)
	ledger(now.Format(time.RFC3339), "", mask, 100, 20)      // today, matched form
	ledger(now.Format(time.RFC3339), row.Key, "", 30, 0)     // today, legacy full-key spelling
	ledger("2026-01-01T00:00:00Z", "", mask, 5000, 0)        // before any window

	t.Run("windows count only their span", func(t *testing.T) {
		for _, tt := range []struct {
			name  string
			since time.Time
			want  int
		}{
			{"day", todayStart, 150},
			{"month", monthStart, 150},
			{"all time", time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC), 5150},
		} {
			if got, err := repo.WindowTokenUsage(row.Key, tt.since.Format(time.RFC3339)); err != nil {
				t.Fatalf("%s: %v", tt.name, err)
			} else if got != tt.want {
				t.Errorf("%s: WindowTokenUsage = %d, want %d", tt.name, got, tt.want)
			}
		}
	})

	t.Run("columns round trip and read back on the key", func(t *testing.T) {
		if err := repo.SetApiKeyWindowQuotas("k-day", 1000, 20000); err != nil {
			t.Fatalf("SetApiKeyWindowQuotas: %v", err)
		}
		fresh, err := repo.GetApiKeyByID("k-day")
		if err != nil || fresh == nil {
			t.Fatalf("reread: %v", err)
		}
		if fresh.DailyQuota == nil || *fresh.DailyQuota != 1000 {
			t.Errorf("DailyQuota = %v, want 1000", fresh.DailyQuota)
		}
		if fresh.MonthlyQuota == nil || *fresh.MonthlyQuota != 20000 {
			t.Errorf("MonthlyQuota = %v, want 20000", fresh.MonthlyQuota)
		}
		// And the key satisfies the limiter's optional windowed reader.
		if got, err := repo.GetApiKeyWindowTokenUsage(fresh.Key, todayStart); err != nil {
			t.Fatalf("GetApiKeyWindowTokenUsage: %v", err)
		} else if got != 150 {
			t.Errorf("GetApiKeyWindowTokenUsage = %d, want %d", got, 120)
		}
	})
}

// derefIntTest exists in the budget test file; reuse a local copy so both
// tests keep their one-line readers.
func windowDeref(p *int) int {
	if p == nil {
		return 0
	}
	return *p
}

var _ = models.APIKey{}
var _ = windowDeref
