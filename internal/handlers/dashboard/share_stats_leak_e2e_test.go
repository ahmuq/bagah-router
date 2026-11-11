package dashboard

import (
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
)

// The share page is public. Its model breakdown must name only the models the
// link granted: the ledger behind the key also carries the operator's own
// traffic and a combo's member names, and printing those reveals what the
// public prefix exists to hide.
//
// This drives the production router end to end — create, issue, seed, read —
// because the leak was in the response, not in the fold.
func TestShareLinks_StatsPublishesOnlyGrantedModels(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	if err := db.EnsureCoreSchema(repo.RawDB()); err != nil {
		t.Fatalf("ensure core schema: %v", err)
	}
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Bansos","expiresInHours":24,"models":["ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017","ahmuq/river/z-ai/GLM-5.3-Flash"],"modelPrefix":"bansos"}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, create)
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	// The create response carries no model list; these are the public names the
	// prefix turned the two granted models into.
	publicModels := []string{"bansos/DeepSeek-V4.1-Flash-1017", "bansos/GLM-5.3-Flash"}

	issue := httptest.NewRequest(http.MethodPost, "/api/share-links/public/"+created.Code+"/issue",
		strings.NewReader(`{"name":"recipient"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, issue)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue = %d: %s", rec.Code, rec.Body.String())
	}
	var issued struct {
		Key string `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode issue: %v", err)
	}

	// The recipient's granted traffic, recorded under the public alias and
	// under the real path the upstream reported.
	seed := func(model string, tokens int) {
		t.Helper()
		if err := repo.InsertUsageHistory("relay", model, "conn-1",
			handlerutil.MaskAPIKey(issued.Key), "/v1/chat/completions",
			tokens, 0, 0, "success", tokens,
			`{"clientIp":"203.0.113.42","userAgent":"codex-cli/1.2.3"}`, `{}`,
			handlerutil.MaskAPIKey(issued.Key)); err != nil {
			t.Fatalf("seed %s: %v", model, err)
		}
	}
	seed(publicModels[0], 1000)
	seed("ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017", 500)
	seed(publicModels[1], 250)
	// The same granted model as an OpenAI-shaped upstream reports it: the bare
	// id, with no provider path. This is the same model, so it must fold.
	seed("GLM-5.3-Flash", 58_500)
	// The operator's own traffic on the same key, and models the link never
	// granted. None of this may reach the public page.
	seed("deepseek-v4.1-flash:free", 25_200_000)
	seed("MiniMax-M2.7", 18_400_000)
	seed("DeepSeek-V4-Flash-0731", 2_200_000)
	seed("GLM-5.2-Flash", 7_777)

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code+"/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stats = %d: %s", rec.Code, rec.Body.String())
	}
	var stats struct {
		Models []struct {
			ModelID  string `json:"modelId"`
			Requests int    `json:"requests"`
			Tokens   int64  `json:"tokens"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}

	got := map[string]int64{}
	for _, m := range stats.Models {
		got[m.ModelID] = m.Tokens
	}
	if len(got) != 2 {
		t.Fatalf("published %v, want exactly the two granted models", got)
	}
	// Both spellings of the granted model fold into its public name.
	if want := int64(1500); got[publicModels[0]] != want {
		t.Errorf("%s = %d tokens, want %d", publicModels[0], got[publicModels[0]], want)
	}
	// 250 under the alias + 58_500 under the bare id the upstream reported.
	if want := int64(58_750); got[publicModels[1]] != want {
		t.Errorf("%s = %d tokens, want %d", publicModels[1], got[publicModels[1]], want)
	}
	for _, leaked := range []string{"deepseek-v4.1-flash:free", "MiniMax-M2.7", "DeepSeek-V4-Flash-0731", "GLM-5.2-Flash"} {
		if _, ok := got[leaked]; ok {
			t.Errorf("%q leaked onto the public page", leaked)
		}
	}
	// No row may expose the provider path either.
	for id := range got {
		if strings.Contains(id, "ahmuq/") {
			t.Errorf("model id %q exposes the provider path", id)
		}
	}
}

// A handoff page renders the revealed key's policy, so its stats must be scoped
// by the key's allowlist. Using the link's own (empty) model list there would
// publish every model the operator ever ran on that key.
func TestShareLinks_StatsScopesHandoffByKeyAllowlist(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	if err := db.EnsureCoreSchema(repo.RawDB()); err != nil {
		t.Fatalf("ensure core schema: %v", err)
	}
	if err := repo.CreateApiKey("hand-key", "sk-handoff-leak-check-1", "hand", "m"); err != nil {
		t.Fatalf("create key: %v", err)
	}
	if err := repo.SetAllowedModels("hand-key", []string{"openai/gpt-4o"}); err != nil {
		t.Fatalf("allow: %v", err)
	}
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"kind":"handoff","keyId":"hand-key","label":"Handoff","expiresInHours":24}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, create)
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}

	seed := func(model string, tokens int) {
		t.Helper()
		if err := repo.InsertUsageHistory("openai", model, "conn-1",
			handlerutil.MaskAPIKey("sk-handoff-leak-check-1"), "/v1/chat/completions",
			tokens, 0, 0, "success", tokens,
			`{"clientIp":"203.0.113.9"}`, `{}`, handlerutil.MaskAPIKey("sk-handoff-leak-check-1")); err != nil {
			t.Fatalf("seed %s: %v", model, err)
		}
	}
	seed("openai/gpt-4o", 100)
	seed("gpt-4o", 50)
	seed("openai/gpt-4o-mini", 400)
	seed("MiniMax-M2.7", 900)

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code+"/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stats = %d: %s", rec.Code, rec.Body.String())
	}
	var stats struct {
		Models []struct {
			ModelID string `json:"modelId"`
			Tokens  int64  `json:"tokens"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if len(stats.Models) != 1 || stats.Models[0].ModelID != "openai/gpt-4o" {
		t.Fatalf("published %+v, want only the key's allowed model", stats.Models)
	}
	if stats.Models[0].Tokens != 150 {
		t.Errorf("tokens = %d, want 150 (both spellings folded)", stats.Models[0].Tokens)
	}
}
