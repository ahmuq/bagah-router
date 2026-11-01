package chat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/db"
)

// A custom model row keyed by a provider-node id whose node was deleted can
// never be routed: resolution needs that row for its base URL and credential.
// Publishing it under the storage id also leaked
// `openai-compatible-chat-<uuid>/<model>` into /v1/models, which is the ugly
// prefix an operator sees after removing a node.
func TestHandleModels_OrphanedNodeModelsAreNotPublished(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("clear connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM providerNodes`); err != nil {
		t.Fatalf("clear nodes: %v", err)
	}
	for _, scope := range []string{"customModels", "disabledModels"} {
		if _, err := database.Exec(`DELETE FROM kv WHERE scope = ?`, scope); err != nil {
			t.Fatalf("clear %s: %v", scope, err)
		}
	}

	const orphanID = "openai-compatible-chat-9ef137a1-a1a5-435d-9c1e-ae47ea032fff"
	if _, err := database.Exec(
		`INSERT INTO kv (scope, key, value) VALUES ('customModels', ?, ?)`,
		orphanID+"|ghost-model|llm",
		`{"providerAlias":"`+orphanID+`","id":"ghost-model","type":"llm","name":"Ghost"}`,
	); err != nil {
		t.Fatalf("seed orphan custom model: %v", err)
	}

	repo := db.NewRepo(database)
	handler := NewChatHandler(repo)
	for _, path := range []string{"/v1/models", "/v1/models?all=1"} {
		rec := httptest.NewRecorder()
		handler.HandleModels(rec, httptest.NewRequest("GET", path, nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: expected 200, got %d", path, rec.Code)
		}
		if strings.Contains(rec.Body.String(), "ghost-model") {
			t.Errorf("%s published an unroutable orphan model", path)
		}
		if strings.Contains(rec.Body.String(), orphanID) {
			t.Errorf("%s leaked a deleted provider-node storage id", path)
		}
	}
}

// A node that still exists keeps publishing under its registered prefix, so the
// orphan exclusion cannot hide a live custom provider.
func TestHandleModels_LiveNodeStillPublishesUnderPrefix(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("clear connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM providerNodes`); err != nil {
		t.Fatalf("clear nodes: %v", err)
	}
	for _, scope := range []string{"customModels", "disabledModels"} {
		if _, err := database.Exec(`DELETE FROM kv WHERE scope = ?`, scope); err != nil {
			t.Fatalf("clear %s: %v", scope, err)
		}
	}

	const (
		nodeID = "openai-compatible-chat-mynode"
		prefix = "mynode"
	)
	if _, err := database.Exec(
		`INSERT INTO providerNodes (id, type, name, data, createdAt, updatedAt) VALUES (?, 'openai-compatible', 'My Node', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`,
		nodeID, `{"prefix":"`+prefix+`","apiType":"chat","baseUrl":"https://api.example.com/v1"}`,
	); err != nil {
		t.Fatalf("seed node: %v", err)
	}
	if _, err := database.Exec(
		`INSERT INTO kv (scope, key, value) VALUES ('customModels', ?, ?)`,
		nodeID+"|live-model|llm",
		`{"providerAlias":"`+nodeID+`","id":"live-model","type":"llm","name":"Live"}`,
	); err != nil {
		t.Fatalf("seed custom model: %v", err)
	}

	repo := db.NewRepo(database)
	handler := NewChatHandler(repo)
	rec := httptest.NewRecorder()
	handler.HandleModels(rec, httptest.NewRequest("GET", "/v1/models?all=1", nil))
	body := rec.Body.String()
	if !strings.Contains(body, `"`+prefix+`/live-model"`) {
		t.Errorf("live node's model missing:\n%s", body)
	}
	if strings.Contains(body, nodeID+"/") {
		t.Errorf("storage id leaked for a live node")
	}
}
