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

	// The editor looks a combo member up by its own spelling (the prefix), and
	// the latency ring records rows under the node id, so both keys have to
	// resolve for a node that exists. A node that was deleted is the other half:
	// its leftover rows stay in kv but must not surface under either spelling.
	t.Run("model meta publishes both spellings for a live node", func(t *testing.T) {
		if err := repo.SetKV("customModels", nodeID+"|meta-model|llm",
			`{"providerAlias":"`+nodeID+`","id":"meta-model","type":"llm","contextWindow":64000}`); err != nil {
			t.Fatalf("seed custom model: %v", err)
		}
		if _, err := repo.RawDB().Exec(
			`INSERT INTO requestDetails (id, timestamp, provider, model, connectionId, status, data)
			 VALUES ('req-pfx-1', '2026-10-06T01:00:00Z', ?, 'meta-model', 'conn-nodepfx', 'success', ?)`,
			nodeID, `{"latency":{"ttft":120,"total":700}}`); err != nil {
			t.Fatalf("seed request detail: %v", err)
		}

		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models/meta", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		var body struct {
			Meta map[string]struct {
				Provider      string `json:"provider"`
				TTFTMs        int64  `json:"ttftMs"`
				ContextWindow int    `json:"contextWindow"`
			} `json:"meta"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		byPrefix, ok := body.Meta[prefix+"|meta-model"]
		if !ok {
			t.Fatalf("prefix key missing: %v", body.Meta)
		}
		if byPrefix.TTFTMs != 120 || byPrefix.ContextWindow != 64000 {
			t.Errorf("prefix entry = %+v, want ttft 120 and the declared 64000", byPrefix)
		}
		byID, ok := body.Meta[nodeID+"|meta-model"]
		if !ok {
			t.Fatalf("node-id key missing: %v", body.Meta)
		}
		if byID.TTFTMs != 120 || byID.ContextWindow != 64000 || byID.Provider != nodeID {
			t.Errorf("node-id entry = %+v, want the same numbers addressed by %s", byID, nodeID)
		}
	})

	t.Run("a deleted node's leftover rows are dropped", func(t *testing.T) {
		const goneID = "openai-compatible-chat-goned"
		if err := repo.SetKV("customModels", goneID+"|ghost-model|llm",
			`{"providerAlias":"`+goneID+`","id":"ghost-model","type":"llm"}`); err != nil {
			t.Fatalf("seed orphan: %v", err)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/models/meta", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d: %s", rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "ghost-model") {
			t.Errorf("deleted node's model surfaced: %s", rec.Body.String())
		}
	})
}
