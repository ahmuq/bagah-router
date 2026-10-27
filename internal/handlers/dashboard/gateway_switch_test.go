package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewaySwitchToggles(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	t.Cleanup(func() { _ = repo.SetGatewayPaused(false) })
	router := setupTestRouter(repo)

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodPut, "/api/gateway/switch", strings.NewReader(`{"paused":true}`)))
	if rec.Code != http.StatusOK {
		t.Fatalf("pause = %d: %s", rec.Code, rec.Body.String())
	}
	if !repo.GetGatewayPaused() {
		t.Fatal("paused flag was not stored")
	}

	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/gateway/switch", nil))
	if !strings.Contains(rec.Body.String(), `"paused":true`) {
		t.Fatalf("get = %s", rec.Body.String())
	}
}
