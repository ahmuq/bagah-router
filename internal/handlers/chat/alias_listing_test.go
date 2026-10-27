package chat

import (
	json "encoding/json/v2"
	"strconv"
	"testing"

	"9router/proxy/internal/db"
	"9router/proxy/internal/models"
)

// TestAliasModelEntriesOnlyListsAllowlistedAliases pins the /v1/models side of
// the share contract: a recipient's listing shows the public alias it may call,
// exact-name only. A wildcard is a permission, not an invitation to publish
// every alias it would match — listing them would leak the operator's whole
// alias namespace to any key holding a pattern.
func TestAliasModelEntriesOnlyListsAllowlistedAliases(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)
	h := NewChatHandler(repo)

	setAlias := func(alias, target string) {
		t.Helper()
		value, _ := json.Marshal(target)
		if err := repo.SetKV("modelAliases", alias, string(value)); err != nil {
			t.Fatalf("alias %s: %v", alias, err)
		}
	}
	setAlias("bansos/DeepSeek-V4.1", "deepseek/deepseek-chat")
	setAlias("bansos/Other", "deepseek/deepseek-reasoner")

	keySeq := 0
	newKey := func(allowed []string) *models.APIKey {
		t.Helper()
		keySeq++
		id := "key-" + strconv.Itoa(keySeq)
		if err := repo.CreateApiKey(id, "sk-"+id, "t", "m"); err != nil {
			t.Fatalf("create key: %v", err)
		}
		if err := repo.SetAllowedModels(id, allowed); err != nil {
			t.Fatalf("allow %v: %v", allowed, err)
		}
		key, err := repo.GetApiKeyByID(id)
		if err != nil || key == nil {
			t.Fatalf("read key: %v", err)
		}
		return key
	}

	t.Run("exact alias is listed with the target's limits", func(t *testing.T) {
		entries := h.aliasModelEntries(newKey([]string{"bansos/DeepSeek-V4.1"}), nil)
		if len(entries) != 1 {
			t.Fatalf("entries = %d, want exactly the allowed alias", len(entries))
		}
		if entries[0].ID != "bansos/DeepSeek-V4.1" {
			t.Errorf("id = %q, want the public name", entries[0].ID)
		}
		if entries[0].OwnedBy != "deepseek" {
			t.Errorf("owned_by = %q, want the alias target's provider", entries[0].OwnedBy)
		}
		if entries[0].ContextLength == nil || *entries[0].ContextLength == 0 {
			t.Errorf("context_length missing: the public name must report real limits")
		}
	})

	t.Run("wildcard lists the aliases it permits", func(t *testing.T) {
		entries := h.aliasModelEntries(newKey([]string{"bansos/*"}), nil)
		if len(entries) != 2 {
			t.Fatalf("entries = %v, want the two aliases inside the namespace", entries)
		}
	})

	t.Run("alias already present is not duplicated", func(t *testing.T) {
		key := newKey([]string{"bansos/DeepSeek-V4.1"})
		existing := h.aliasModelEntries(key, nil)
		again := h.aliasModelEntries(key, existing)
		if len(again) != 0 {
			t.Fatalf("duplicate entries = %v, want none", again)
		}
	})
}
