package chat

import (
	"context"
	json "encoding/json/v2"
	"testing"

	"9router/proxy/internal/db"
)

// TestResolveModelAliasFirst pins the ordering the share page depends on: an
// exact alias containing a slash ("bansos/DeepSeek-V4.1") must resolve as an
// alias before the provider/model split turns "bansos" into a provider that
// does not exist.
func TestResolveModelAliasFirst(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)
	h := NewChatHandler(repo)

	setAlias := func(alias, target string) {
		t.Helper()
		value, _ := json.Marshal(target)
		if err := repo.SetKV("modelAliases", alias, string(value)); err != nil {
			t.Fatalf("set alias %s: %v", alias, err)
		}
	}

	t.Run("slashed alias resolves to its provider target", func(t *testing.T) {
		setAlias("bansos/DeepSeek-V4.1", "deepseek/deepseek-chat")
		info, err := h.resolveModel(context.Background(), "bansos/DeepSeek-V4.1")
		if err != nil {
			t.Fatalf("resolveModel: %v", err)
		}
		if info.Provider != "deepseek" || info.Model != "deepseek-chat" {
			t.Fatalf("resolved = %s/%s, want deepseek/deepseek-chat", info.Provider, info.Model)
		}
	})

	t.Run("alias chains follow to the final target", func(t *testing.T) {
		setAlias("bansos/short", "bansos/DeepSeek-V4.1")
		info, err := h.resolveModel(context.Background(), "bansos/short")
		if err != nil {
			t.Fatalf("resolveModel: %v", err)
		}
		if info.Provider != "deepseek" || info.Model != "deepseek-chat" {
			t.Fatalf("chained resolved = %s/%s, want deepseek/deepseek-chat", info.Provider, info.Model)
		}
	})

	t.Run("alias cycle terminates", func(t *testing.T) {
		setAlias("bansos/a", "bansos/b")
		setAlias("bansos/b", "bansos/a")
		if _, err := h.resolveModel(context.Background(), "bansos/a"); err == nil {
			// A cycle has no concrete provider: an error is the honest answer,
			// and either way the call must terminate.
			t.Fatalf("cycle resolved without error")
		}
	})
}
