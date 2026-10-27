package dashboard

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/providers"
)

// The provider page's edit control talks to this route; the caps route is what
// it reads back. Both sides are pinned here so a save that stores a row but
// never publishes it (or the reverse) fails in CI instead of on a provider
// whose numbers stay wrong after the operator fixes them.
func TestHandleSetModelLimits_StoresAndPublishes(t *testing.T) {
	providers.ClearAllModelLimitsOverrides()
	t.Cleanup(providers.ClearAllModelLimitsOverrides)

	repo := setupTestRepoForCaps(t)
	router := setupTestRouter(repo)

	const body = `{"provider":"claude","model":"claude-opus-5-5","contextWindow":200000,"maxOutput":32000}`
	req := httptest.NewRequest(http.MethodPut, "/api/models/limits", strings.NewReader(body))
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT /models/limits = %d: %s", rec.Code, rec.Body.String())
	}

	rows, err := repo.GetKVScope(modelLimitsScope)
	if err != nil {
		t.Fatalf("read stored overrides: %v", err)
	}
	if rows[modelLimitsKey("claude", "claude-opus-5-5")] == "" {
		t.Fatalf("override was not persisted; rows = %v", rows)
	}

	status, caps := fetchCaps(t, "claude")
	if status != http.StatusOK {
		t.Fatalf("GET caps = %d", status)
	}
	entry := caps["claude-opus-5-5"]
	if entry.ContextWindow != 200000 || entry.MaxOutput != 32000 {
		t.Errorf("caps = %d/%d, want 200000/32000", entry.ContextWindow, entry.MaxOutput)
	}
	if !entry.LimitsOverridden {
		t.Error("caps does not mark the limits as overridden; the row cannot offer a reset")
	}

	// Clearing is the same route with both numbers at zero.
	clear := `{"provider":"claude","model":"claude-opus-5-5","contextWindow":0,"maxOutput":0}`
	req = httptest.NewRequest(http.MethodPut, "/api/models/limits", strings.NewReader(clear))
	rec = httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("clear = %d: %s", rec.Code, rec.Body.String())
	}
	rows, _ = repo.GetKVScope(modelLimitsScope)
	if rows[modelLimitsKey("claude", "claude-opus-5-5")] != "" {
		t.Error("cleared override is still stored")
	}
	_, caps = fetchCaps(t, "claude")
	if caps["claude-opus-5-5"].LimitsOverridden {
		t.Error("caps still reports the cleared override")
	}
}

func TestHandleSetModelLimits_RejectsBadInput(t *testing.T) {
	providers.ClearAllModelLimitsOverrides()
	t.Cleanup(providers.ClearAllModelLimitsOverrides)
	router := setupTestRouter(setupTestRepoForCaps(t))

	tests := []struct {
		name string
		body string
	}{
		{"output above context", `{"provider":"claude","model":"m","contextWindow":1000,"maxOutput":2000}`},
		{"negative limit", `{"provider":"claude","model":"m","contextWindow":-1,"maxOutput":0}`},
		{"missing model", `{"provider":"claude","model":"","contextWindow":1000,"maxOutput":10}`},
		{"missing provider", `{"provider":"","model":"m","contextWindow":1000,"maxOutput":10}`},
		{"not json", `{`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPut, "/api/models/limits", strings.NewReader(tt.body))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400: %s", rec.Code, rec.Body.String())
			}
		})
	}
}
