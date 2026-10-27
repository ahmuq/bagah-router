package dashboard

import (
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
