package db

import (
	"context"
	"testing"
)

// The Details tab's status chips ask the server, not the loaded page: a page of
// 20 can hide every error in a window. The predicate lives in the same query as
// the window floor, so the page and its total always describe the same set.
func TestGetRequestDetailsPagedFiltersByStatus(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()

	if _, err := database.Exec(`CREATE TABLE requestDetails (
		id TEXT PRIMARY KEY,
		timestamp TEXT NOT NULL,
		provider TEXT,
		model TEXT,
		connectionId TEXT,
		status TEXT,
		data TEXT
	);`); err != nil {
		t.Fatalf("create requestDetails: %v", err)
	}
	// One row per vocabulary the ledger actually writes: empty (older rows),
	// "ok", "success", "error", and a non-success outcome.
	if _, err := database.Exec(`INSERT INTO requestDetails (id, timestamp, provider, model, status, data) VALUES
		('req-empty',   '2026-03-01T00:00:00Z', 'openai', 'gpt-5.5', '',          '{}'),
		('req-ok',      '2026-03-02T00:00:00Z', 'openai', 'gpt-5.5', 'ok',        '{}'),
		('req-success', '2026-03-03T00:00:00Z', 'openai', 'gpt-5.5', 'success',   '{}'),
		('req-error',   '2026-03-04T00:00:00Z', 'openai', 'gpt-5.5', 'error',     '{}'),
		('req-timeout', '2026-03-05T00:00:00Z', 'openai', 'gpt-5.5', 'cancelled', '{}');`); err != nil {
		t.Fatalf("seed requestDetails: %v", err)
	}

	tests := []struct {
		name      string
		status    string
		wantIDs   []string
		wantTotal int
	}{
		{
			name:      "no filter reads every row",
			status:    "",
			wantIDs:   []string{"req-timeout", "req-error", "req-success", "req-ok", "req-empty"},
			wantTotal: 5,
		},
		{
			name:      "ok folds empty, ok and success",
			status:    "ok",
			wantIDs:   []string{"req-success", "req-ok", "req-empty"},
			wantTotal: 3,
		},
		{
			name:      "error is everything else",
			status:    "error",
			wantIDs:   []string{"req-timeout", "req-error"},
			wantTotal: 2,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rows, total, err := NewRepo(database).GetRequestDetailsPaged(context.Background(), 50, 0, "", tt.status, "", "")
			if err != nil {
				t.Fatalf("GetRequestDetailsPaged: %v", err)
			}
			if total != tt.wantTotal {
				t.Errorf("total = %d, want %d", total, tt.wantTotal)
			}
			got := make([]string, len(rows))
			for i, row := range rows {
				got[i] = row.ID
			}
			if len(got) != len(tt.wantIDs) {
				t.Fatalf("ids = %v, want %v", got, tt.wantIDs)
			}
			for i := range got {
				if got[i] != tt.wantIDs[i] {
					t.Errorf("ids[%d] = %q, want %q (full: %v)", i, got[i], tt.wantIDs[i], got)
				}
			}
		})
	}
}
