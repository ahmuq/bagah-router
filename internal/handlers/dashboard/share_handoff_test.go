package dashboard

import (
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A handoff link reveals one existing key; it never issues another, and its
// public read names the key it was created for.
func TestShareLinks_HandoffRevealsOneKey(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	if err := repo.CreateApiKey("k-hand", "sk-handoff-abcdefghijkl", "hand", "m"); err != nil {
		t.Fatalf("seed key: %v", err)
	}
	router := setupTestRouter(repo)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/share-links",
		strings.NewReader(`{"kind":"handoff","keyId":"k-hand","expiresInHours":24}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("create handoff = %d: %s", rec.Code, rec.Body.String())
	}
	var created struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode: %v", err)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/share-links/public/"+created.Code, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("public read = %d: %s", rec.Code, rec.Body.String())
	}
	var payload struct {
		Kind string `json:"kind"`
		Key  string `json:"key"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &payload); err != nil {
		t.Fatalf("decode public: %v", err)
	}
	if payload.Kind != "handoff" || payload.Key != "sk-handoff-abcdefghijkl" {
		t.Fatalf("payload = %+v", payload)
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/share-links/public/"+created.Code+"/issue", nil))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("issue on handoff = %d, want 400", rec.Code)
	}
}
