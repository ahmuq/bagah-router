package db

import (
	"testing"
)

func setupAuditTestRepo(t *testing.T) (*Repo, func()) {
	t.Helper()
	database, cleanup := setupTestDB(t)
	if err := EnsureAdminAuditLog(database); err != nil {
		cleanup()
		t.Fatalf("ensure adminAuditLog: %v", err)
	}
	return NewRepo(database), cleanup
}

// TestAdminAuditCursorPagination pins the keyset contract the audit endpoint
// serves: pages never overlap, never skip a row, and stay stable when two
// entries share a created_at second (the id tie-break decides).
func TestAdminAuditCursorPagination(t *testing.T) {
	repo, cleanup := setupAuditTestRepo(t)
	defer cleanup()

	pageSize := 3
	for i := 0; i < 7; i++ {
		entry := &AdminAuditLog{
			Actor:  "tester",
			Action: "api_key.created",
			Target: "key-" + string(rune('a'+i)),
			// Every row shares one second, so createdAt alone would order
			// them unstably without the id tie-break.
			CreatedAt: "2026-01-02T03:04:05Z",
		}
		if err := repo.InsertAdminAudit(entry); err != nil {
			t.Fatalf("insert %d: %v", i, err)
		}
	}

	seen := map[string]bool{}
	cursor := ""
	pages := 0
	for {
		page, err := repo.ListAdminAuditLogs(t.Context(), pageSize, cursor, "", "")
		if err != nil {
			t.Fatalf("list: %v", err)
		}
		if len(page.Entries) == 0 {
			break
		}
		for _, e := range page.Entries {
			if seen[e.ID] {
				t.Fatalf("duplicate row %s across pages", e.ID)
			}
			seen[e.ID] = true
		}
		pages++
		if page.NextCursor == "" {
			break
		}
		cursor = page.NextCursor
		if pages > 10 {
			t.Fatalf("cursor never terminated after %d pages", pages)
		}
	}
	if len(seen) != 7 || pages != 3 {
		t.Fatalf("saw %d rows across %d pages, want 7 rows across 3 pages", len(seen), pages)
	}

	t.Run("action filter returns only that action", func(t *testing.T) {
		if err := repo.InsertAdminAudit(&AdminAuditLog{Actor: "tester", Action: "backup.vacuum"}); err != nil {
			t.Fatalf("insert vacuum: %v", err)
		}
		page, err := repo.ListAdminAuditLogs(t.Context(), 10, "", "backup.vacuum", "")
		if err != nil {
			t.Fatalf("list filtered: %v", err)
		}
		if len(page.Entries) != 1 || page.Entries[0].Action != "backup.vacuum" {
			t.Fatalf("filtered page = %+v, want exactly the vacuum row", page.Entries)
		}
	})

	t.Run("action filter is a prefix match", func(t *testing.T) {
		// The audit page's placeholder suggests "api_key."; an exact predicate
		// answered zero rows for it.
		page, err := repo.ListAdminAuditLogs(t.Context(), 50, "", "api_key.", "")
		if err != nil {
			t.Fatalf("prefix list: %v", err)
		}
		if len(page.Entries) == 0 {
			t.Fatalf("prefix filter returned none, want the api_key.* rows")
		}
		for _, e := range page.Entries {
			if len(e.Action) < len("api_key.") || e.Action[:len("api_key.")] != "api_key." {
				t.Fatalf("row action %q does not match the prefix", e.Action)
			}
		}
	})

	t.Run("actor filter isolates one actor", func(t *testing.T) {
		if err := repo.InsertAdminAudit(&AdminAuditLog{Actor: "someone-else", Action: "api_key.created"}); err != nil {
			t.Fatalf("insert other actor: %v", err)
		}
		page, err := repo.ListAdminAuditLogs(t.Context(), 20, "", "", "someone-else")
		if err != nil {
			t.Fatalf("list by actor: %v", err)
		}
		if len(page.Entries) != 1 || page.Entries[0].Actor != "someone-else" {
			t.Fatalf("actor page = %+v, want exactly the other-actor row", page.Entries)
		}
	})

	t.Run("empty action is rejectable", func(t *testing.T) {
		if err := repo.InsertAdminAudit(&AdminAuditLog{Actor: "tester"}); err == nil {
			t.Fatalf("insert with empty action must fail")
		}
	})
}
