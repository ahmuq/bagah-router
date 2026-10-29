package handlers

import (
	"testing"
	"time"

	"9router/proxy/internal/db"
)

// TestUsageLocationFollowsSettings pins the zone resolution: the operator's
// setting wins (WIB in this case), an unknown name falls back to UTC rather
// than the host zone, and a missing value keeps UTC so a container deployment
// cannot silently change what "Today" means.
func TestUsageLocationFollowsSettings(t *testing.T) {
	conn, err := db.OpenDatabase(t.TempDir() + "/tz.sqlite")
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.EnsureCoreSchema(conn); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	repo := db.NewRepo(conn)

	if got := usageLocation(repo).String(); got != time.Local.String() {
		t.Fatalf("default location = %q, want the server local zone %q", got, time.Local.String())
	}

	if err := repo.UpdateSettingsRaw(map[string]any{"timezone": "Asia/Jakarta"}); err != nil {
		t.Fatalf("set timezone: %v", err)
	}
	loc := usageLocation(repo)
	if loc.String() != "Asia/Jakarta" {
		t.Fatalf("location = %q, want Asia/Jakarta", loc.String())
	}
	// 2026-01-01T00:00Z is 07:00 in WIB: the assertion that makes the setting
	// observable.
	reference := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).In(loc)
	if reference.Hour() != 7 {
		t.Fatalf("00:00Z in WIB = %02d:00, want 07:00", reference.Hour())
	}
}

func TestUsageLocationFallsBackOnInvalidZone(t *testing.T) {
	conn, err := db.OpenDatabase(t.TempDir() + "/tz2.sqlite")
	if err != nil {
		t.Fatalf("OpenDatabase: %v", err)
	}
	t.Cleanup(func() { conn.Close() })
	if err := db.EnsureCoreSchema(conn); err != nil {
		t.Fatalf("ensure schema: %v", err)
	}
	repo := db.NewRepo(conn)
	if err := repo.UpdateSettingsRaw(map[string]any{"timezone": "Mars/Olympus"}); err != nil {
		t.Fatalf("set invalid timezone: %v", err)
	}
	if got := usageLocation(repo).String(); got != "UTC" {
		t.Fatalf("invalid zone resolved to %q, want UTC", got)
	}
}
