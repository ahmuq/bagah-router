package dashboard

import (
	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/providers"
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A share link is an enrollment: the link carries policy, and the recipient
// mints its own key. These are the behaviours that make it safe to hand out.
func TestShareLinks_EnrollmentLifecycle(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Alice","expiresInHours":24,"models":["claude-opus-5-5"],"rpm":60,"tpm":1000,"concurrency":4}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, create)
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Code      string `json:"code"`
		ExpiresAt string `json:"expiresAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode create: %v", err)
	}
	if len(created.Code) < 16 {
		t.Fatalf("share code %q is too short to be unguessable", created.Code)
	}

	public := httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, public)
	if rec.Code != http.StatusOK {
		t.Fatalf("public read = %d: %s", rec.Code, rec.Body.String())
	}
	var policy struct {
		Kind   string   `json:"kind"`
		Models []string `json:"models"`
		RPM    int      `json:"rpm"`
		Key    string   `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &policy); err != nil {
		t.Fatalf("decode public: %v", err)
	}
	if policy.Key != "" {
		t.Error("the public link must not reveal an existing secret")
	}
	if policy.Kind != "enroll" || policy.RPM != 60 || len(policy.Models) != 1 {
		t.Fatalf("policy = %+v, want an enroll link with the stored policy", policy)
	}

	issue := httptest.NewRequest(http.MethodPost, "/api/share-links/public/"+created.Code+"/issue",
		strings.NewReader(`{"name":"Alice laptop"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, issue)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue = %d: %s", rec.Code, rec.Body.String())
	}
	var issued struct {
		Key  string `json:"key"`
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode issue: %v", err)
	}
	if !strings.HasPrefix(issued.Key, "sk-") || issued.ID == "" || issued.Name != "Alice laptop" {
		t.Fatalf("issued = %+v", issued)
	}

	keys, err := repo.GetApiKeys()
	if err != nil {
		t.Fatalf("GetApiKeys: %v", err)
	}
	found := false
	for _, key := range keys {
		if key.ID == issued.ID {
			found = true
			if key.RateLimitRPM == nil || *key.RateLimitRPM != 60 {
				t.Errorf("issued key rpm = %v, want 60", key.RateLimitRPM)
			}
			if key.RateLimitConcurrency == nil || *key.RateLimitConcurrency != 4 {
				t.Errorf("issued key concurrency = %v, want 4", key.RateLimitConcurrency)
			}
		}
	}
	if !found {
		t.Fatalf("issued key %s is not in the key table", issued.ID)
	}
	models, err := repo.GetAllowedModels(issued.ID)
	if err != nil {
		t.Fatalf("GetAllowedModels: %v", err)
	}
	if len(models) != 1 || models[0] != "claude-opus-5-5" {
		t.Errorf("issued key allowlist = %v, want the link's model", models)
	}

	revoke := httptest.NewRequest(http.MethodDelete, "/api/share-links/"+created.Code, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, revoke)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/share-links/public/"+created.Code+"/issue", nil))
	if rec.Code != http.StatusGone {
		t.Fatalf("issue after revoke = %d, want 410", rec.Code)
	}

	expired := shareLink{
		Code:      "expired-code",
		Label:     "old",
		CreatedAt: time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339),
		ExpiresAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
	}
	raw, _ := json.Marshal(expired)
	if err := repo.SetKV(shareLinksScope, expired.Code, string(raw)); err != nil {
		t.Fatalf("seed expired link: %v", err)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/share-links/public/expired-code/issue", nil))
	if rec.Code != http.StatusGone {
		t.Fatalf("expired issue = %d, want 410", rec.Code)
	}
}

func TestShareLinks_RefuseBadRequests(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/share-links", strings.NewReader(`{`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bad JSON = %d, want 400", rec.Code)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/share-links", strings.NewReader(`{"rpm":-1}`)))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("negative limit = %d, want 400", rec.Code)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/does-not-exist", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing link = %d, want 404", rec.Code)
	}
}

// TestShareLinks_PublicModelPrefix pins the provider-hiding flow: a link built
// with a public prefix exposes "<prefix>/<short-name>" only, registers those
// aliases so recipients can actually call them, and refuses to take over an
// alias that already belongs to another model.
func TestShareLinks_PublicModelPrefix(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	const realModel = "ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017"
	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Bansos","expiresInHours":24,"models":["`+realModel+`"],"modelPrefix":"bansos"}`))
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

	public := httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, public)
	if rec.Code != http.StatusOK {
		t.Fatalf("public read = %d: %s", rec.Code, rec.Body.String())
	}
	var policy struct {
		Models      []string `json:"models"`
		ModelPrefix string   `json:"modelPrefix"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &policy); err != nil {
		t.Fatalf("decode public: %v", err)
	}
	if len(policy.Models) != 1 || policy.Models[0] != "bansos/DeepSeek-V4.1-Flash-1017" {
		t.Fatalf("public models = %v, want the aliased name only", policy.Models)
	}
	if policy.ModelPrefix != "bansos" {
		t.Errorf("modelPrefix = %q, want bansos", policy.ModelPrefix)
	}

	target, err := repo.GetModelAlias("bansos/DeepSeek-V4.1-Flash-1017")
	if err != nil {
		t.Fatalf("read alias: %v", err)
	}
	if target != realModel {
		t.Fatalf("alias target = %q, want %q — a displayed name callers cannot use is a lie", target, realModel)
	}

	t.Run("recreating the same link policy is idempotent", func(t *testing.T) {
		again := httptest.NewRequest(http.MethodPost, "/api/share-links",
			strings.NewReader(`{"label":"Bansos 2","models":["`+realModel+`"],"modelPrefix":"bansos"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, again)
		if rec.Code != http.StatusOK {
			t.Fatalf("idempotent create = %d: %s", rec.Code, rec.Body.String())
		}
	})

	t.Run("a different model with the same short name is a conflict", func(t *testing.T) {
		clash := httptest.NewRequest(http.MethodPost, "/api/share-links",
			strings.NewReader(`{"label":"Clash","models":["other/provider/x/DeepSeek-V4.1-Flash-1017"],"modelPrefix":"bansos"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, clash)
		if rec.Code != http.StatusConflict {
			t.Fatalf("clashing create = %d, want 409 (body: %s)", rec.Code, rec.Body.String())
		}
	})
}

// TestShareLinks_PurgeRemovesRecord pins "Delete" as distinct from "Revoke":
// the record is gone from the list and the public page answers 404, while a
// second purge is a clean 404 rather than a resurrected link.
func TestShareLinks_PurgeRemovesRecord(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Temp","expiresInHours":24,"models":["deepseek/deepseek-chat"]}`))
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

	purge := httptest.NewRequest(http.MethodDelete, "/api/share-links/"+created.Code+"/purge", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, purge)
	if rec.Code != http.StatusOK {
		t.Fatalf("purge = %d: %s", rec.Code, rec.Body.String())
	}

	public := httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, public)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("public read after purge = %d, want 404 (body: %s)", rec.Code, rec.Body.String())
	}

	list := httptest.NewRequest(http.MethodGet, "/api/share-links", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, list)
	if rec.Code != http.StatusOK {
		t.Fatalf("list = %d: %s", rec.Code, rec.Body.String())
	}
	var listed struct {
		Links []map[string]any `json:"links"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed.Links) != 0 {
		t.Fatalf("links after purge = %d, want 0", len(listed.Links))
	}

	again := httptest.NewRequest(http.MethodDelete, "/api/share-links/"+created.Code+"/purge", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, again)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("second purge = %d, want 404", rec.Code)
	}
}

// TestShareLinks_EditUpdatesLinkAndIssuedKeys pins the edit contract: the link
// stores the new policy, newly added models get their public aliases, and the
// keys the link already issued follow the new allowlist — an operator who
// removed a model expects recipients to lose it.
func TestShareLinks_EditUpdatesLinkAndIssuedKeys(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Edit me","expiresInHours":24,"models":["deepseek/deepseek-chat"],"modelPrefix":"bansos","rpm":60}`))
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

	// Issue a key so there is something to sync.
	issue := httptest.NewRequest(http.MethodPost, "/api/share-links/public/"+created.Code+"/issue",
		strings.NewReader(`{"name":"recipient"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, issue)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue = %d: %s", rec.Code, rec.Body.String())
	}
	var issued struct {
		KeyID string `json:"keyId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode issue: %v", err)
	}

	update := httptest.NewRequest(http.MethodPut, "/api/share-links/"+created.Code,
		strings.NewReader(`{"label":"Edited","expiresInHours":48,"models":["bansos/DeepSeek-V4.1-Flash-1017","deepseek/deepseek-reasoner"],"modelPrefix":"bansos","rpm":30,"dailyLimit":1000,"notes":{"title":"Rules"}}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, update)
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d: %s", rec.Code, rec.Body.String())
	}

	var public struct {
		Label       string   `json:"label"`
		Models      []string `json:"models"`
		ModelPrefix string   `json:"modelPrefix"`
		DailyLimit  int      `json:"dailyLimit"`
		Notes       struct {
			Title string `json:"title"`
		} `json:"notes"`
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("public read = %d: %s", rec.Code, rec.Body.String())
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &public); err != nil {
		t.Fatalf("decode public: %v", err)
	}
	if public.Label != "Edited" || public.DailyLimit != 1000 || public.Notes.Title != "Rules" {
		t.Fatalf("edited policy = %+v", public)
	}
	// The already-public name is kept verbatim (no double prefix); the newly
	// added real model gets aliased into the namespace.
	wantAlias := "bansos/DeepSeek-V4.1-Flash-1017"
	wantNew := "bansos/deepseek-reasoner"
	foundOld, foundNew := false, false
	for _, m := range public.Models {
		switch m {
		case wantAlias:
			foundOld = true
		case wantNew:
			foundNew = true
		}
	}
	if !foundOld || !foundNew {
		t.Fatalf("models = %v, want %q and %q", public.Models, wantAlias, wantNew)
	}

	allowed, err := repo.GetAllowedModels(issued.KeyID)
	if err != nil {
		t.Fatalf("read issued key allowlist: %v", err)
	}
	if len(allowed) != 2 {
		t.Fatalf("issued key allowlist = %v, want the edited two models", allowed)
	}

	t.Run("an edit that would collide two short names is refused", func(t *testing.T) {
		// Two different real models sharing one public short name: the alias
		// would point at whichever was written second, so the edit must 409
		// instead of silently redirecting one of them.
		req := httptest.NewRequest(http.MethodPut, "/api/share-links/"+created.Code,
			strings.NewReader(`{"models":["a/x/DeepSeek-V4.1","b/y/DeepSeek-V4.1"],"modelPrefix":"bansos"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusConflict {
			t.Fatalf("colliding edit = %d, want 409 (body: %s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("unknown link is a clean 404", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPut, "/api/share-links/nope",
			strings.NewReader(`{"label":"x"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNotFound {
			t.Fatalf("update unknown = %d, want 404", rec.Code)
		}
	})
}

// TestShareLinks_IssueRecordsProvenanceAndRevokeRevokesFamily pins the
// reference's issued-child contract: a minted key carries the link code and
// the claiming address, and revoking the link deactivates every key it minted
// instead of leaving working credentials behind.
func TestShareLinks_IssueRecordsProvenanceAndRevokeRevokesFamily(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Family","expiresInHours":24,"models":["deepseek/deepseek-chat"]}`))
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

	issue := httptest.NewRequest(http.MethodPost, "/api/share-links/public/"+created.Code+"/issue",
		strings.NewReader(`{"name":"recipient"}`))
	issue.RemoteAddr = "203.0.113.7:51234"
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, issue)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue = %d: %s", rec.Code, rec.Body.String())
	}
	var issued struct {
		KeyID string `json:"keyId"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &issued); err != nil {
		t.Fatalf("decode issue: %v", err)
	}

	key, err := repo.GetApiKeyByID(issued.KeyID)
	if err != nil || key == nil {
		t.Fatalf("read issued key: %v", err)
	}
	if key.ShareLinkCode != created.Code {
		t.Errorf("shareLinkCode = %q, want %q", key.ShareLinkCode, created.Code)
	}
	if key.IssuedClientIP != "203.0.113.7" {
		t.Errorf("issuedClientIp = %q, want 203.0.113.7", key.IssuedClientIP)
	}
	if key.IssuedClientIPKey != "ipv4:203.0.113.7" {
		t.Errorf("issuedClientIpKey = %q, want ipv4:203.0.113.7", key.IssuedClientIPKey)
	}

	var revokedKeys int
	revoke := httptest.NewRequest(http.MethodDelete, "/api/share-links/"+created.Code, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, revoke)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}
	var revokeBody struct {
		RevokedKeys int `json:"revokedKeys"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &revokeBody); err != nil {
		t.Fatalf("decode revoke: %v", err)
	}
	revokedKeys = revokeBody.RevokedKeys
	if revokedKeys != 1 {
		t.Errorf("revokedKeys = %d, want 1", revokedKeys)
	}

	key, err = repo.GetApiKeyByID(issued.KeyID)
	if err != nil || key == nil {
		t.Fatalf("reread issued key: %v", err)
	}
	if key.IsActive != 0 {
		t.Errorf("issued key isActive = %d, want 0 after the link was revoked", key.IsActive)
	}
}

// TestShareLinks_StatsEndpoint pins the public stats route: the family fold
// reads the ledger with the mask the writer uses, counts the issued key's
// traffic, and masks recipient addresses before they leave the gateway.
func TestShareLinks_StatsEndpoint(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	// The stats read folds usageHistory, which the minimal dashboard fixture
	// does not create.
	if err := db.EnsureCoreSchema(repo.RawDB()); err != nil {
		t.Fatalf("ensure core schema: %v", err)
	}
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Stats","expiresInHours":24,"models":["deepseek/deepseek-chat"],"modelPrefix":"bansos"}`))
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

	// The ledger writes clientKey with handlerutil.MaskAPIKey and keeps the
	// address in meta.
	if err := repo.InsertUsageHistory("deepseek", "deepseek-chat", "conn-1",
		handlerutil.MaskAPIKey(issued.Key), "/v1/chat/completions",
		100, 50, 0, "success", 150,
		`{"clientIp":"203.0.113.42","userAgent":"codex-cli/1.2.3"}`, `{}`, handlerutil.MaskAPIKey(issued.Key)); err != nil {
		t.Fatalf("seed usage: %v", err)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code+"/stats", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("stats = %d: %s", rec.Code, rec.Body.String())
	}
	var stats struct {
		Totals struct {
			Requests    int   `json:"requests"`
			TotalTokens int64 `json:"totalTokens"`
			TodayTokens int64 `json:"todayTokens"`
		} `json:"totals"`
		ClientIps []struct {
			IP         string  `json:"ip"`
			ClientType *string `json:"clientType"`
		} `json:"clientIps"`
		Models []struct {
			ModelID string `json:"modelId"`
		} `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &stats); err != nil {
		t.Fatalf("decode stats: %v", err)
	}
	if stats.Totals.Requests != 1 || stats.Totals.TotalTokens != 150 || stats.Totals.TodayTokens != 150 {
		t.Fatalf("totals = %+v, want the seeded request", stats.Totals)
	}
	if len(stats.ClientIps) != 1 || stats.ClientIps[0].IP != "203.0.113.xxx" {
		t.Fatalf("clientIps = %+v, want the reference's a.b.c.xxx mask", stats.ClientIps)
	}
	if stats.ClientIps[0].ClientType == nil || *stats.ClientIps[0].ClientType != "codex" {
		t.Fatalf("clientType = %v, want the codex agent badge", stats.ClientIps[0].ClientType)
	}
	if len(stats.Models) != 1 || stats.Models[0].ModelID != "bansos/deepseek-chat" {
		t.Fatalf("models = %+v, want the public prefixed name", stats.Models)
	}
}

// TestShareLinks_HandoffPolicyIsTheKeysOwn pins that a handoff page describes
// the revealed key, not the link: limits and models the link never applied
// told recipients "unlimited" about a capped key.
func TestShareLinks_HandoffPolicyIsTheKeysOwn(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	if err := repo.CreateApiKey("hand-key", "sk-handoff-abcdefghijkl", "handoff", "m"); err != nil {
		t.Fatalf("create key: %v", err)
	}
	if err := repo.SetApiKeyRateLimit("hand-key", 12, 34, 2); err != nil {
		t.Fatalf("set limits: %v", err)
	}
	if err := repo.SetAllowedModels("hand-key", []string{"deepseek/deepseek-chat"}); err != nil {
		t.Fatalf("allow: %v", err)
	}

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"kind":"handoff","keyId":"hand-key","expiresInHours":24,"models":[],"oneTimeLimit":999}`))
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

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("public = %d: %s", rec.Code, rec.Body.String())
	}
	var policy struct {
		RPM    int      `json:"requestsPerMinute"`
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &policy); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if policy.RPM != 12 {
		t.Errorf("rpm = %d, want the key's own 12", policy.RPM)
	}
	if len(policy.Models) != 1 || policy.Models[0] != "deepseek/deepseek-chat" {
		t.Errorf("models = %v, want the key's allowlist", policy.Models)
	}
}

// TestShareLinks_UpdatePropagatesPolicyToIssuedKeys pins the other half of the
// edit contract: saving new limits must reach keys already in recipients'
// hands, or an operator tightening a link after abuse tightens nobody.
func TestShareLinks_UpdatePropagatesPolicyToIssuedKeys(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"label":"Tighten","expiresInHours":24,"models":["deepseek/deepseek-chat"]}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, create)
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d", rec.Code)
	}
	var created struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	issue := httptest.NewRequest(http.MethodPost, "/api/share-links/public/"+created.Code+"/issue",
		strings.NewReader(`{"name":"r"}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, issue)
	if rec.Code != http.StatusOK {
		t.Fatalf("issue = %d: %s", rec.Code, rec.Body.String())
	}
	var issued struct {
		KeyID string `json:"keyId"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &issued)

	update := httptest.NewRequest(http.MethodPut, "/api/share-links/"+created.Code,
		strings.NewReader(`{"rpm":5,"tpm":6,"concurrency":2,"dailyLimit":1000,"monthlyLimit":2000,"oneTimeLimit":3000}`))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, update)
	if rec.Code != http.StatusOK {
		t.Fatalf("update = %d: %s", rec.Code, rec.Body.String())
	}

	key, err := repo.GetApiKeyByID(issued.KeyID)
	if err != nil || key == nil {
		t.Fatalf("read key: %v", err)
	}
	if key.RateLimitRPM == nil || *key.RateLimitRPM != 5 {
		t.Errorf("rpm = %v, want 5", key.RateLimitRPM)
	}
	if key.DailyQuota == nil || *key.DailyQuota != 1000 {
		t.Errorf("daily quota = %v, want 1000", key.DailyQuota)
	}
	if key.MonthlyQuota == nil || *key.MonthlyQuota != 2000 {
		t.Errorf("monthly quota = %v, want 2000", key.MonthlyQuota)
	}
	if key.TokenQuota == nil || *key.TokenQuota != 3000 {
		t.Errorf("lifetime budget = %v, want 3000", key.TokenQuota)
	}
}

// TestShareLinks_CreateDedupesModels pins the create-side dedupe: the share
// page renders models in keyed blocks, and a repeated line crashed it.
func TestShareLinks_CreateDedupesModels(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)
	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"expiresInHours":24,"models":["deepseek/deepseek-chat","deepseek/deepseek-chat"," deepseek/deepseek-chat "]}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, create)
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil))
	var policy struct {
		Models []string `json:"models"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &policy)
	if len(policy.Models) != 1 {
		t.Fatalf("models = %v, want one deduped entry", policy.Models)
	}
}

// TestShareLinks_HandoffModelsRestrictTheKey pins the handoff form's meaning:
// an "allowed models" list on a handoff link restricts the revealed key
// itself. Before this, the form accepted a list the gateway never applied and
// the key kept its unrestricted allowlist.
func TestShareLinks_HandoffModelsRestrictTheKey(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	if err := repo.CreateApiKey("h-key", "sk-handoff-models-abcdef", "h", "m"); err != nil {
		t.Fatalf("create key: %v", err)
	}

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"kind":"handoff","keyId":"h-key","expiresInHours":24,"models":["deepseek/deepseek-chat","deepseek/deepseek-reasoner"]}`))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, create)
	if rec.Code != http.StatusOK {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)

	allowed, err := repo.GetAllowedModels("h-key")
	if err != nil {
		t.Fatalf("read allowlist: %v", err)
	}
	if len(allowed) != 2 {
		t.Fatalf("key allowlist = %v, want the two handoff models", allowed)
	}

	t.Run("the revealed key is stamped as data-plane", func(t *testing.T) {
		key, err := repo.GetApiKeyByID("h-key")
		if err != nil || key == nil {
			t.Fatalf("read key: %v", err)
		}
		if key.ShareLinkCode != created.Code {
			t.Fatalf("shareLinkCode = %q, want %q — an unstamped handoff key reaches the dashboard gate as an operator credential", key.ShareLinkCode, created.Code)
		}

		// Pre-fix links carry no stamp; opening the page retrofits it.
		if err := repo.SetApiKeyShareLinkCode("h-key", ""); err != nil {
			t.Fatalf("clear stamp: %v", err)
		}
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("public read = %d", rec.Code)
		}
		key, _ = repo.GetApiKeyByID("h-key")
		if key.ShareLinkCode != created.Code {
			t.Fatalf("lazy stamp missing after public read: %q", key.ShareLinkCode)
		}
	})

	t.Run("revoking the link deactivates the revealed key", func(t *testing.T) {
		rec = httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/share-links/"+created.Code, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
		}
		key, err := repo.GetApiKeyByID("h-key")
		if err != nil || key == nil {
			t.Fatalf("reread key: %v", err)
		}
		if key.IsActive != 0 {
			t.Fatalf("key isActive = %d, want 0 after the handoff link was revoked", key.IsActive)
		}
	})

	t.Run("edit narrows the key again", func(t *testing.T) {
		update := httptest.NewRequest(http.MethodPut, "/api/share-links/"+created.Code,
			strings.NewReader(`{"models":["deepseek/deepseek-chat"]}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, update)
		if rec.Code != http.StatusOK {
			t.Fatalf("update = %d: %s", rec.Code, rec.Body.String())
		}
		allowed, err := repo.GetAllowedModels("h-key")
		if err != nil {
			t.Fatalf("read allowlist: %v", err)
		}
		if len(allowed) != 1 || allowed[0] != "deepseek/deepseek-chat" {
			t.Fatalf("key allowlist = %v, want exactly the edited model", allowed)
		}
	})

	t.Run("empty list leaves the key's policy alone", func(t *testing.T) {
		// Empty input means "no change" for handoff: there is no way to tell
		// "restrict to nothing" apart from "I did not touch this", and wiping
		// an operator's allowlist on a blank form is the worse mistake.
		if err := repo.SetAllowedModels("h-key", []string{"deepseek/deepseek-chat"}); err != nil {
			t.Fatalf("reset allowlist: %v", err)
		}
		update := httptest.NewRequest(http.MethodPut, "/api/share-links/"+created.Code,
			strings.NewReader(`{"models":[]}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, update)
		if rec.Code != http.StatusOK {
			t.Fatalf("update = %d: %s", rec.Code, rec.Body.String())
		}
		allowed, err := repo.GetAllowedModels("h-key")
		if err != nil || len(allowed) != 1 {
			t.Fatalf("key allowlist = %v (%v), want it untouched", allowed, err)
		}
	})
}

// TestShareModelInfoUsesDeclaredLimits pins the share card's numbers: the
// capability chain keys operator declarations by provider, and shareModelInfo
// used to pass "" — so a custom model declared 1M/384k rendered the catalog's
// 124k output on the public page.
func TestShareModelInfoUsesDeclaredLimits(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	h := NewDashboardHandler(repo)

	const provider = "sharecaps-test-provider"
	const model = provider + "/DeepSeek-V4.1-Flash-1017"
	providers.SetModelLimitsOverride(provider, model, 1_000_000, 384_000)

	info := h.shareModelInfo([]string{model})[model]
	if info == nil {
		t.Fatalf("modelInfo missing for %s", model)
	}
	if info["contextLength"] != int64(1_000_000) {
		t.Errorf("contextLength = %v, want the declared 1000000", info["contextLength"])
	}
	if info["maxOutputTokens"] != int64(384_000) {
		t.Errorf("maxOutputTokens = %v, want the declared 384000 (not a catalog fallback)", info["maxOutputTokens"])
	}

	t.Run("alias resolves to the declared target limits", func(t *testing.T) {
		value, _ := json.Marshal(model)
		if err := repo.SetKV("modelAliases", "bansos/DeepSeek-V4.1-Flash-1017", string(value)); err != nil {
			t.Fatalf("set alias: %v", err)
		}
		info := h.shareModelInfo([]string{"bansos/DeepSeek-V4.1-Flash-1017"})["bansos/DeepSeek-V4.1-Flash-1017"]
		if info == nil || info["maxOutputTokens"] != int64(384_000) {
			t.Fatalf("aliased modelInfo = %+v, want the target's declared limits", info)
		}
	})
}

// TestShareLinks_HandoffSingleOwnerAndPurgeRelease pins the family bookkeeping:
// one key cannot be revealed by two handoff links (the single stamp would be
// fought over), and purging the only handoff releases the stamp so the key is
// not barred from the dashboard with no link left to explain it.
func TestShareLinks_HandoffSingleOwnerAndPurgeRelease(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	if err := repo.CreateApiKey("solo-key", "sk-handoff-solo-abcdef", "solo", "m"); err != nil {
		t.Fatalf("create key: %v", err)
	}
	create := func(label string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPost, "/api/share-links",
			strings.NewReader(`{"kind":"handoff","keyId":"solo-key","expiresInHours":24,"label":"`+label+`"}`))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		return rec
	}

	first := create("first")
	if first.Code != http.StatusOK {
		t.Fatalf("first handoff = %d: %s", first.Code, first.Body.String())
	}
	var created struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(first.Body.Bytes(), &created)

	t.Run("a second handoff for the same key is refused", func(t *testing.T) {
		rec := create("second")
		if rec.Code != http.StatusConflict {
			t.Fatalf("second handoff = %d, want 409 (body: %s)", rec.Code, rec.Body.String())
		}
	})

	t.Run("purging the only handoff releases the key stamp", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/share-links/"+created.Code+"/purge", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("purge = %d: %s", rec.Code, rec.Body.String())
		}
		key, err := repo.GetApiKeyByID("solo-key")
		if err != nil || key == nil {
			t.Fatalf("read key: %v", err)
		}
		if key.ShareLinkCode != "" {
			t.Fatalf("shareLinkCode = %q after purge, want the stamp released", key.ShareLinkCode)
		}
	})
}
