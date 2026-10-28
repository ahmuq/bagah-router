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

// TestGetRequestDetailsPagedFiltersByHTTPCode pins the requests table's code
// chips: "403" must match the JSON httpStatus, not the status vocabulary — the
// chip used to be normalised away and listed the unfiltered page.
func TestGetRequestDetailsPagedFiltersByHTTPCode(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := NewRepo(database)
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
	if _, err := database.Exec(`INSERT INTO requestDetails (id, timestamp, provider, model, status, data) VALUES
		('r-200',    '2026-03-06T00:00:00Z', 'openai', 'm', 'success', '{"httpStatus":200}'),
		('r-legacy', '2026-03-06T01:00:00Z', 'openai', 'm', 'success', '{}'),
		('r-403',    '2026-03-07T00:00:00Z', 'openai', 'm', 'error',   '{"httpStatus":403}'),
		('r-502',    '2026-03-08T00:00:00Z', 'openai', 'm', 'error',   '{"httpStatus":502}'),
		('r-noerr',  '2026-03-09T00:00:00Z', 'openai', 'm', 'error',   '{}');`); err != nil {
		t.Fatalf("seed requestDetails: %v", err)
	}

	t.Run("code chips match exactly their code", func(t *testing.T) {
		for _, tt := range []struct {
			code string
			want int
		}{
			{"403", 1},
			{"502", 1},
			// 200 owns the coded success and the pre-code row, because
			// StatusCounts counts both under 200.
			{"200", 2},
		} {
			rows, total, err := repo.GetRequestDetailsPaged(context.Background(), 10, 0, "", tt.code, "", "")
			if err != nil {
				t.Fatalf("code %s: %v", tt.code, err)
			}
			if total != tt.want || len(rows) != tt.want {
				t.Fatalf("code %s: total=%d rows=%d, want %d", tt.code, total, len(rows), tt.want)
			}
		}
	})

	t.Run("error chip is the legacy no-code bucket only", func(t *testing.T) {
		rows, total, err := repo.GetRequestDetailsPaged(context.Background(), 10, 0, "", "error", "", "")
		if err != nil {
			t.Fatalf("error filter: %v", err)
		}
		if total != 1 || len(rows) != 1 || rows[0].ID != "r-noerr" {
			t.Fatalf("error rows = %v (total %d), want only r-noerr", rows, total)
		}
	})
}

// TestRequestDetailListCarriesClientUserAgent pins the row's client label: the
// API Key cell shows the caller's agent under the key, sourced from the stored
// detail payload.
func TestRequestDetailListCarriesClientUserAgent(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()
	repo := NewRepo(database)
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
	if _, err := database.Exec(`INSERT INTO requestDetails (id, timestamp, provider, model, status, data) VALUES
		('r-agent', '2026-03-06T00:00:00Z', 'openai', 'm', 'success', '{"clientUserAgent":"codex-cli/1.2.3","clientIp":"203.0.113.7"}')`); err != nil {
		t.Fatalf("seed requestDetails: %v", err)
	}
	rows, total, err := repo.GetRequestDetailsPaged(context.Background(), 10, 0, "", "", "", "")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 || len(rows) != 1 {
		t.Fatalf("rows = %d (total %d)", len(rows), total)
	}
	if rows[0].ClientUserAgent != "codex-cli/1.2.3" {
		t.Fatalf("clientUserAgent = %q, want the stored UA", rows[0].ClientUserAgent)
	}
}
