package dashboard

import (
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/providers"
)

func TestFindDuplicateConnection(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()

	insert := func(id, name, data string) {
		t.Helper()
		if err := repo.CreateProviderConnectionFull(id, "codebuddy-intl", "oauth", name, nil, data); err != nil {
			t.Fatalf("insert %s: %v", id, err)
		}
	}
	insert("conn-1", "Account A", `{"accessToken":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWQifQ.xxx"}`)
	insert("conn-2", "Account B", `{"accessToken":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWQifQ.yyy"}`)
	insert("conn-3", "Other", `{"accessToken":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWUifQ.zzz"}`)

	h := &DashboardHandler{Repo: repo}
	dup, dupData := h.findDuplicateConnection("codebuddy-intl", map[string]any{
		"accessToken": "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWQifQ.zzz",
	})
	if dup == nil || dup.ID != "conn-1" {
		t.Fatalf("duplicate = %+v, want conn-1", dup)
	}
	if providers.IdentityOf("codebuddy-intl", dupData).Kind != "jwtSubject" {
		t.Fatalf("identity kind = %q, want jwtSubject", providers.IdentityOf("codebuddy-intl", dupData).Kind)
	}

	if dup, _ := h.findDuplicateConnection("codebuddy-intl", map[string]any{
		"accessToken": "eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLW5ldyJ9.qqq",
	}); dup != nil {
		t.Fatalf("unexpected duplicate %q for a new account", dup.ID)
	}
}

// A second connection for the same account must be refused with the typed 409,
// and `replace: true` must rewrite the existing row instead of adding one:
// fallback walks rows in order, so two rows for one account lock the same quota
// twice.
func TestHandleCreateConnection_DuplicateAccount(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	if err := repo.CreateProviderConnectionFull("conn-existing", "codebuddy-intl", "oauth", "Account A", nil,
		`{"accessToken":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWQifQ.xxx"}`); err != nil {
		t.Fatalf("seed connection: %v", err)
	}
	h := &DashboardHandler{Repo: repo}

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/connections", strings.NewReader(body))
		h.HandleCreateConnection(rec, req)
		return rec
	}
	payload := `{"provider":"codebuddy-intl","authType":"oauth","name":"Account B","data":{` +
		`"accessToken":"eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiJ1c2VyLWQifQ.zzz","refreshToken":"new-refresh"}}`

	rec := post(payload)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d, want 409; body=%s", rec.Code, rec.Body.String())
	}
	var conflict struct {
		Code      string `json:"code"`
		Duplicate struct {
			ExistingID   string `json:"existingId"`
			IdentityKind string `json:"identityKind"`
		} `json:"duplicate"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conflict); err != nil {
		t.Fatalf("decode conflict: %v", err)
	}
	if conflict.Code != "duplicate" || conflict.Duplicate.ExistingID != "conn-existing" || conflict.Duplicate.IdentityKind != "jwtSubject" {
		t.Fatalf("conflict = %+v", conflict)
	}

	replacePayload := strings.Replace(payload, `"name":"Account B"`, `"name":"Account B","replace":true`, 1)
	rec = post(replacePayload)
	if rec.Code != http.StatusOK {
		t.Fatalf("replace status = %d, want 200; body=%s", rec.Code, rec.Body.String())
	}
	var replaced struct {
		ID       string `json:"id"`
		Replaced bool   `json:"replaced"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &replaced); err != nil {
		t.Fatalf("decode replace: %v", err)
	}
	if !replaced.Replaced || replaced.ID != "conn-existing" {
		t.Fatalf("replace response = %+v, want replaced conn-existing", replaced)
	}
	conns, err := repo.GetProviderConnections("codebuddy-intl", false)
	if err != nil {
		t.Fatalf("list connections: %v", err)
	}
	if len(conns) != 1 {
		t.Fatalf("connections = %d, want 1 after replace", len(conns))
	}
	conn, err := repo.GetProviderConnectionByID("conn-existing")
	if err != nil || conn == nil {
		t.Fatalf("reload connection: %v", err)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(conn.Data), &data); err != nil {
		t.Fatalf("decode stored data: %v", err)
	}
	if data["refreshToken"] != "new-refresh" {
		t.Fatalf("stored refreshToken = %v, want the replacement payload", data["refreshToken"])
	}
}
