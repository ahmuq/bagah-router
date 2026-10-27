package dashboard

import (
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// A share link is a public bearer capability for a key; the whole feature is
// these four behaviours — create, read without a session, expire, revoke.
func TestShareLinks_CreateReadExpireRevoke(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	if err := repo.CreateApiKey("k-share", "sk-share-abcdefghijklmnop", "shared key", "m"); err != nil {
		t.Fatalf("seed key: %v", err)
	}
	router := setupTestRouter(repo)

	create := httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"keyId":"k-share","label":"Alice","expiresInHours":24}`))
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

	list := httptest.NewRequest(http.MethodGet, "/api/share-links", nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, list)
	var listed struct {
		Links []struct {
			Code   string `json:"code"`
			Status string `json:"status"`
			Label  string `json:"label"`
		} `json:"links"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listed); err != nil {
		t.Fatalf("decode list: %v", err)
	}
	if len(listed.Links) != 1 || listed.Links[0].Status != "active" || listed.Links[0].Label != "Alice" {
		t.Fatalf("list = %+v, want one active Alice link", listed.Links)
	}

	public := httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, public)
	if rec.Code != http.StatusOK {
		t.Fatalf("public read = %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Key     string `json:"key"`
		Label   string `json:"label"`
		BaseURL string `json:"baseUrl"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode public: %v", err)
	}
	if payload.Key != "sk-share-abcdefghijklmnop" || payload.Label != "Alice" || payload.BaseURL == "" {
		t.Fatalf("public payload = %+v", payload)
	}

	revoke := httptest.NewRequest(http.MethodDelete, "/api/share-links/"+created.Code, nil)
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, revoke)
	if rec.Code != http.StatusOK {
		t.Fatalf("revoke = %d: %s", rec.Code, rec.Body.String())
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil))
	if rec.Code != http.StatusGone {
		t.Fatalf("revoked public read = %d, want 410", rec.Code)
	}

	// Expiry is evaluated on every read, so a link that outlives its window
	// stops answering without anything having to sweep the table.
	expired := shareLink{
		Code:      "expired-code",
		KeyID:     "k-share",
		Label:     "old",
		CreatedAt: time.Now().Add(-48 * time.Hour).UTC().Format(time.RFC3339),
		ExpiresAt: time.Now().Add(-time.Hour).UTC().Format(time.RFC3339),
	}
	raw, _ := json.Marshal(expired)
	if err := repo.SetKV(shareLinksScope, expired.Code, string(raw)); err != nil {
		t.Fatalf("seed expired link: %v", err)
	}
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/expired-code", nil))
	if rec.Code != http.StatusGone {
		t.Fatalf("expired public read = %d, want 410", rec.Code)
	}
}

func TestShareLinks_RefuseBadRequests(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	tests := []struct {
		name string
		body string
	}{
		{"unknown key", `{"keyId":"nope"}`},
		{"not json", `{`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/share-links", strings.NewReader(tt.body)))
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
		})
	}

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/does-not-exist", nil))
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing link = %d, want 404", rec.Code)
	}
}
