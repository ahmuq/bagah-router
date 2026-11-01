package dashboard

import (
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// A custom provider node is stored under an id like
// "openai-compatible-chat-<suffix>" while the operator names it with a prefix.
// Every dashboard surface an operator reads has to show the prefix: a dropdown
// that offered the storage id made a provider they had named look unnameable.
func TestDashboardSurfaces_UseProviderNodePrefix(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	t.Cleanup(cleanup)

	const (
		nodeID = "openai-compatible-chat-nodepfx"
		prefix = "nodepfx"
	)
	if _, err := repo.CreateProviderNode(nodeID, "openai-compatible", "Node Pfx",
		`{"prefix":"`+prefix+`","apiType":"chat","baseUrl":"https://api.example.com/v1"}`); err != nil {
		t.Fatalf("seed provider node: %v", err)
	}
	if err := repo.CreateProviderConnection("conn-nodepfx", nodeID, "api-key", "Node Pfx key", "sk-test"); err != nil {
		t.Fatalf("seed connection: %v", err)
	}

	// The meta handler reads the latency ring, which needs a table the shared
	// fixture does not create.
	if _, err := repo.RawDB().Exec(`CREATE TABLE IF NOT EXISTS requestDetails (
		id TEXT PRIMARY KEY, timestamp TEXT, provider TEXT, model TEXT,
		connectionId TEXT, status TEXT, data TEXT
	)`); err != nil {
		t.Fatalf("create requestDetails: %v", err)
	}

	router := setupTestRouter(repo)

	t.Run("usage providers label the node with its prefix", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/usage/providers", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Providers []struct {
				ID   string `json:"id"`
				Name string `json:"name"`
			} `json:"providers"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		found := false
		for _, p := range body.Providers {
			if p.ID != nodeID {
				continue
			}
			found = true
			if p.Name != prefix {
				t.Errorf("name = %q, want the node prefix %q", p.Name, prefix)
			}
		}
		if !found {
			t.Fatalf("node missing from the provider dropdown: %+v", body.Providers)
		}
	})

	t.Run("model meta is keyed by the prefix, not the storage id", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models/meta", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Meta map[string]any `json:"meta"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if strings.Contains(rec.Body.String(), nodeID) {
			t.Errorf("model meta leaked the node storage id: %s", rec.Body.String())
		}
	})
}
