package db

import (
	"context"
	"testing"
)

// The dashboard chips are HTTP codes, so the aggregate has to group by the
// code recorded in meta and fall back to the status word for rows written
// before the code existed.
func TestUsageStatusCountsSinceGroupsByHTTPCode(t *testing.T) {
	database, cleanup := setupTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`CREATE TABLE usageHistory (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL, provider TEXT, model TEXT, connectionId TEXT,
		apiKey TEXT, endpoint TEXT, promptTokens INTEGER DEFAULT 0,
		completionTokens INTEGER DEFAULT 0, cost REAL DEFAULT 0, status TEXT,
		tokens TEXT, meta TEXT, clientKey TEXT DEFAULT ''
	);`); err != nil {
		t.Fatalf("schema: %v", err)
	}
	if _, err := database.Exec(`INSERT INTO usageHistory (timestamp, status, meta) VALUES
		('2026-03-01T00:00:00Z', 'success', '{"httpStatus":200}'),
		('2026-03-01T00:01:00Z', 'success', '{"httpStatus":200}'),
		('2026-03-01T00:02:00Z', 'error',   '{"httpStatus":429}'),
		('2026-03-01T00:03:00Z', 'error',   '{"httpStatus":503}'),
		('2026-03-01T00:04:00Z', 'success', '{}'),
		('2026-03-01T00:05:00Z', 'error',   '{}');`); err != nil {
		t.Fatalf("seed: %v", err)
	}

	counts, err := NewRepo(database).UsageStatusCountsSince(context.Background(), "")
	if err != nil {
		t.Fatalf("counts: %v", err)
	}
	want := map[string]int64{"200": 3, "429": 1, "503": 1, "error": 1}
	for code, n := range want {
		if counts[code] != n {
			t.Errorf("counts[%q] = %d, want %d (all: %v)", code, counts[code], n, counts)
		}
	}
}
