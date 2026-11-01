package chat

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/db"
)

// A custom provider node stores its display prefix on the node row, and a
// connection created from that node stores only its credential. Publishing the
// model list must read the node's prefix anyway: reading the connection alone
// published `openai-compatible-chat-<suffix>/<model>` — the storage id — for a
// node the operator had explicitly named.
func TestHandleModels_UsesProviderNodePrefixWhenConnectionHasNone(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("clear connections: %v", err)
	}
	for _, scope := range []string{"customModels", "disabledModels"} {
		if _, err := database.Exec(`DELETE FROM kv WHERE scope = ?`, scope); err != nil {
			t.Fatalf("clear %s: %v", scope, err)
		}
	}

	const (
		nodeID = "openai-compatible-chat-sako"
		prefix = "sako"
	)
	if _, err := database.Exec(
		`INSERT INTO providerNodes (id, type, name, data, createdAt, updatedAt) VALUES (?, 'openai-compatible', 'Sako', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`,
		nodeID, `{"prefix":"`+prefix+`","apiType":"chat","baseUrl":"https://api.sakoo.biz.id/v1"}`,
	); err != nil {
		t.Fatalf("seed providerNode: %v", err)
	}
	if _, err := database.Exec(
		`INSERT INTO kv (scope, key, value) VALUES ('customModels', ?, ?)`,
		nodeID+"|bansos/deepseek-v4.1-flash|llm",
		`{"providerAlias":"`+nodeID+`","id":"bansos/deepseek-v4.1-flash","type":"llm","name":"DeepSeek V4.1 Flash"}`,
	); err != nil {
		t.Fatalf("seed custom model: %v", err)
	}
	// No "prefix" anywhere on the connection: this is what the dashboard writes
	// for a node-backed connection.
	if _, err := database.Exec(
		`INSERT INTO providerConnections (id, provider, authType, name, priority, isActive, data, createdAt, updatedAt) VALUES
		 ('conn-sako', ?, 'api-key', 'Key 11', 1, 1, '{"apiKey":"sk-test"}', '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`,
		nodeID,
	); err != nil {
		t.Fatalf("seed connection: %v", err)
	}

	repo := db.NewRepo(database)
	handler := NewChatHandler(repo)
	rec := httptest.NewRecorder()
	handler.HandleModels(rec, httptest.NewRequest("GET", "/v1/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	body := rec.Body.String()
	if !strings.Contains(body, `"`+prefix+`/bansos/deepseek-v4.1-flash"`) {
		t.Errorf("expected the node prefix to be published:\n%s", body)
	}
	if strings.Contains(body, nodeID+"/") {
		t.Errorf("a provider-node storage id leaked into the model list:\n%s", body)
	}
}
