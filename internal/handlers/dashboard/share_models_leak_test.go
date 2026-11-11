package dashboard

import (
	"testing"

	"9router/proxy/internal/db"
)

// A share link promises a fixed set of models. The ledger's model column is
// whatever the upstream answered with, and that is a different set: aliases,
// combo members, alternative spellings and the operator's own traffic all land
// there. Publishing any of them would print names the link never granted —
// which is exactly the leak the public prefix exists to prevent.
func TestPublicizeShareModelsPublishesOnlyTheLinksModels(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	h := &DashboardHandler{Repo: repo}

	if err := repo.SetKV("modelAliases", "bansos/DeepSeek-V4.1-Flash-1017",
		`"ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017"`); err != nil {
		t.Fatalf("seed alias: %v", err)
	}
	if err := repo.SetKV("modelAliases", "bansos/GLM-5.3-Flash",
		`"ahmuq/river/z-ai/GLM-5.3-Flash"`); err != nil {
		t.Fatalf("seed alias: %v", err)
	}

	promised := []string{"bansos/DeepSeek-V4.1-Flash-1017", "bansos/GLM-5.3-Flash"}
	ledger := []db.ShareFamilyModelRow{
		// The two granted models, under their public alias and under the real
		// path the upstream reported.
		{ModelID: "bansos/DeepSeek-V4.1-Flash-1017", Requests: 1106, Tokens: 101_300_000},
		{ModelID: "ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017", Requests: 10, Tokens: 1_000},
		{ModelID: "DeepSeek-V4.1-Flash-1017", Requests: 5, Tokens: 500},
		{ModelID: "bansos/GLM-5.3-Flash", Requests: 67, Tokens: 58_500},
		// Traffic that has nothing to do with the link's grant: combo members
		// and other spellings of models it never promised.
		{ModelID: "deepseek-v4.1-flash:free", Requests: 251, Tokens: 25_200_000},
		{ModelID: "MiniMax-M2.7", Requests: 250, Tokens: 18_400_000},
		{ModelID: "DeepSeek-V4-Flash-0731", Requests: 858, Tokens: 2_200_000},
	}

	got := h.publicizeShareModels("bansos", promised, ledger)
	if len(got) != 2 {
		names := make([]string, len(got))
		for i, r := range got {
			names[i] = r.ModelID
		}
		t.Fatalf("published %v, want only the two promised models", names)
	}

	byID := map[string]db.ShareFamilyModelRow{}
	for _, row := range got {
		byID[row.ModelID] = row
	}
	ds, ok := byID["bansos/DeepSeek-V4.1-Flash-1017"]
	if !ok {
		t.Fatalf("missing bansos/DeepSeek-V4.1-Flash-1017 in %v", byID)
	}
	// Three spellings of one model collapse into one row, so the numbers stay
	// honest instead of splitting the same model across lines.
	if ds.Requests != 1121 || ds.Tokens != 101_301_500 {
		t.Errorf("deepseek row = %d req / %d tok, want 1121 / 101301500", ds.Requests, ds.Tokens)
	}
	if _, ok := byID["bansos/GLM-5.3-Flash"]; !ok {
		t.Errorf("missing bansos/GLM-5.3-Flash in %v", byID)
	}
}

// A combo granted by name logs its members, never the combo, so the members
// must fold into the combo's own public name rather than being dropped.
func TestPublicizeShareModelsFoldsComboMembers(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	h := &DashboardHandler{Repo: repo}

	if err := repo.SetKV("modelAliases", "bansos/family",
		`"deepseek-family"`); err != nil {
		t.Fatalf("seed alias: %v", err)
	}
	if _, err := repo.RawDB().Exec(
		`INSERT INTO combos (id, name, models, strategy, createdAt, updatedAt)
		 VALUES ('combo-1', 'deepseek-family', '["openai/gpt-4o","openai/gpt-4o-mini"]', 'fallback', '2026-01-01T00:00:00Z', '2026-01-01T00:00:00Z')`,
	); err != nil {
		t.Fatalf("seed combo: %v", err)
	}

	got := h.publicizeShareModels("bansos", []string{"bansos/family"}, []db.ShareFamilyModelRow{
		{ModelID: "openai/gpt-4o", Requests: 3, Tokens: 30},
		{ModelID: "gpt-4o-mini", Requests: 2, Tokens: 20},
		{ModelID: "unrelated/model", Requests: 9, Tokens: 90},
	})
	if len(got) != 1 || got[0].ModelID != "bansos/family" {
		t.Fatalf("published %+v, want one row named bansos/family", got)
	}
	if got[0].Requests != 5 || got[0].Tokens != 50 {
		t.Errorf("combo row = %d req / %d tok, want 5 / 50", got[0].Requests, got[0].Tokens)
	}
}

// A patterned grant has no single public name to fold onto, so the ledger's own
// id is published for the rows it matches — and only those.
func TestPublicizeShareModelsKeepsPatternsScoped(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	h := &DashboardHandler{Repo: repo}

	got := h.publicizeShareModels("bansos", []string{"bansos/claude-*"}, []db.ShareFamilyModelRow{
		{ModelID: "anthropic/claude-sonnet", Requests: 4, Tokens: 40},
		{ModelID: "openai/gpt-4o", Requests: 7, Tokens: 70},
	})
	if len(got) != 1 || got[0].ModelID != "anthropic/claude-sonnet" {
		t.Fatalf("published %+v, want only the claude row", got)
	}
}

// A handoff key belongs to the operator as well: the ledger behind it carries
// their own traffic. A link that grants no prefix still only publishes the
// models it granted.
func TestPublicizeShareModelsWithoutPrefixStillScopes(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	h := &DashboardHandler{Repo: repo}

	got := h.publicizeShareModels("", []string{"openai/gpt-4o"}, []db.ShareFamilyModelRow{
		{ModelID: "openai/gpt-4o", Requests: 5, Tokens: 50},
		{ModelID: "gpt-4o", Requests: 2, Tokens: 20},
		{ModelID: "openai/gpt-4o-mini", Requests: 40, Tokens: 400},
	})
	if len(got) != 1 || got[0].ModelID != "openai/gpt-4o" {
		t.Fatalf("published %+v, want only openai/gpt-4o", got)
	}
	if got[0].Requests != 7 || got[0].Tokens != 70 {
		t.Errorf("row = %d req / %d tok, want 7 / 70 (both spellings folded)", got[0].Requests, got[0].Tokens)
	}
}

// A link that grants no models at all means "everything"; the page then keeps
// the ledger's own names, since there is no grant to scope against.
func TestPublicizeShareModelsUnrestrictedLinkKeepsLedger(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	h := &DashboardHandler{Repo: repo}

	ledger := []db.ShareFamilyModelRow{{ModelID: "openai/gpt-4o", Requests: 1, Tokens: 10}}
	got := h.publicizeShareModels("", nil, ledger)
	if len(got) != 1 || got[0].ModelID != "openai/gpt-4o" {
		t.Fatalf("published %+v, want the ledger row for an unrestricted link", got)
	}
}
