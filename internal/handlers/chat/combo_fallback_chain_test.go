package chat

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"9router/proxy/internal/db"
)

// Port of upstream 38e29580 (PR #807). Two adaptations for this fork:
//   - the upstream tests assert the winning combo through the `x-9router-combo`
//     response header; this fork does not publish route metadata headers, so
//     those assertions are dropped (status, body, and which upstream was
//     dialled are still checked).
//   - retryable-failure mocks answer 500 instead of upstream's 503: both are
//     retryable for the chain, but the transport's 503 policy burns ~6s of
//     backoff per failure, which would make these tests needlessly slow.

func TestComboFallbackChain_Success(t *testing.T) {
	primaryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":{"message":"primary unavailable"}}`))
	}))
	defer primaryServer.Close()

	fallbackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"fallback answered"}}]}`))
	}))
	defer fallbackServer.Close()

	database, cleanup := setupChatTestDB(t)
	t.Cleanup(cleanup)

	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("clear connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}
	seedConnDB(t, database, "openai", "conn-p", "sk-mock", primaryServer.URL)
	seedConnDB(t, database, "deepseek", "conn-f", "sk-mock", fallbackServer.URL)

	modelsPrimary, _ := json.Marshal([]string{"openai/gpt-4o"})
	modelsFallback, _ := json.Marshal([]string{"deepseek/deepseek-chat"})
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('c10', 'primary-combo', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(modelsPrimary))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('c20', 'fallback-combo', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(modelsFallback))

	repo := db.NewRepo(database)
	if err := repo.SetComboStrategy("primary-combo", db.ComboStrategy{
		Strategy:       "fallback",
		FallbackCombos: []string{"fallback-combo"},
	}); err != nil {
		t.Fatalf("SetComboStrategy: %v", err)
	}

	h := NewChatHandler(repo)
	req := httptest.NewRequest(http.MethodPost, "/chat/completions", strings.NewReader(`{"model":"primary-combo","messages":[{"role":"user","content":"hi"}],"stream":false}`))
	rec := httptest.NewRecorder()
	h.HandleChatCompletions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from fallback combo, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "fallback answered") {
		t.Errorf("unexpected body: %s", rec.Body.String())
	}
}

func TestComboFallbackChain_NonRetryable400(t *testing.T) {
	primaryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadRequest)
		w.Write([]byte(`{"error":{"message":"bad request model not supported"}}`))
	}))
	defer primaryServer.Close()

	fallbackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		t.Error("fallback combo should not be called on 400 bad request")
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"should not happen"}}]}`))
	}))
	defer fallbackServer.Close()

	database, cleanup := setupChatTestDB(t)
	t.Cleanup(cleanup)

	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("clear connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}
	seedConnDB(t, database, "openai", "conn-p", "sk-mock", primaryServer.URL)
	seedConnDB(t, database, "deepseek", "conn-f", "sk-mock", fallbackServer.URL)

	modelsPrimary, _ := json.Marshal([]string{"openai/gpt-4o"})
	modelsFallback, _ := json.Marshal([]string{"deepseek/deepseek-chat"})
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('c10', 'primary-combo', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(modelsPrimary))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('c20', 'fallback-combo', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(modelsFallback))

	repo := db.NewRepo(database)
	if err := repo.SetComboStrategy("primary-combo", db.ComboStrategy{
		Strategy:       "fallback",
		FallbackCombos: []string{"fallback-combo"},
	}); err != nil {
		t.Fatalf("SetComboStrategy: %v", err)
	}

	h := NewChatHandler(repo)
	req := httptest.NewRequest(http.MethodPost, "/chat/completions", strings.NewReader(`{"model":"primary-combo","messages":[{"role":"user","content":"hi"}],"stream":false}`))
	rec := httptest.NewRecorder()
	h.HandleChatCompletions(rec, req)

	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 Bad Request, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestNestedComboExpansion_AndCyclePrevention(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	t.Cleanup(cleanup)

	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}

	mRoot, _ := json.Marshal([]string{"sub1"})
	mSub1, _ := json.Marshal([]string{"sub2"})
	mSub2, _ := json.Marshal([]string{"openai/gpt-4o"})

	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('r', 'root-combo', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mRoot))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('s1', 'sub1', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mSub1))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('s2', 'sub2', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mSub2))

	repo := db.NewRepo(database)
	h := NewChatHandler(repo)

	info, err := h.ResolveModel(context.Background(), "root-combo")
	if err != nil {
		t.Fatalf("failed to resolve root-combo: %v", err)
	}
	if info.Model != "gpt-4o" || info.Provider != "openai" {
		t.Errorf("unexpected resolved info: %+v", info)
	}
	if len(info.ComboModels) != 1 || info.ComboModels[0] != "openai/gpt-4o" {
		t.Errorf("expected nested expansion to leave one leaf, got %v", info.ComboModels)
	}

	mA, _ := json.Marshal([]string{"comboB"})
	mB, _ := json.Marshal([]string{"comboA"})
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('ca', 'comboA', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mA))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('cb', 'comboB', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mB))

	if _, err := h.ResolveModel(context.Background(), "comboA"); err == nil {
		t.Error("expected error or failure on cyclic combo reference, got nil")
	}
}

func TestComboFallbackChain_MultiFallback_A_to_B_to_C(t *testing.T) {
	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":{"message":"server A unavailable"}}`))
	}))
	defer serverA.Close()

	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":{"message":"server B unavailable"}}`))
	}))
	defer serverB.Close()

	serverC := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"answered by combo C"}}]}`))
	}))
	defer serverC.Close()

	database, cleanup := setupChatTestDB(t)
	t.Cleanup(cleanup)

	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("clear connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}
	seedConnDB(t, database, "openai", "conn-a", "sk-mock", serverA.URL)
	seedConnDB(t, database, "groq", "conn-b", "sk-mock", serverB.URL)
	seedConnDB(t, database, "deepseek", "conn-c", "sk-mock", serverC.URL)

	mA, _ := json.Marshal([]string{"openai/gpt-4o"})
	mB, _ := json.Marshal([]string{"groq/qwen"})
	mC, _ := json.Marshal([]string{"deepseek/deepseek-chat"})

	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('ca', 'combo-a', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mA))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('cb', 'combo-b', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mB))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('cc', 'combo-c', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mC))

	repo := db.NewRepo(database)
	// combo-a has fallbackCombos: ["combo-b", "combo-c"]; combo-b has no
	// fallbacks of its own, so its failure must not end the parent chain.
	if err := repo.SetComboStrategy("combo-a", db.ComboStrategy{
		Strategy:       "fallback",
		FallbackCombos: []string{"combo-b", "combo-c"},
	}); err != nil {
		t.Fatalf("SetComboStrategy: %v", err)
	}

	h := NewChatHandler(repo)
	req := httptest.NewRequest(http.MethodPost, "/chat/completions", strings.NewReader(`{"model":"combo-a","messages":[{"role":"user","content":"hi"}],"stream":false}`))
	rec := httptest.NewRecorder()
	h.HandleChatCompletions(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from combo-c after combo-b failed, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "answered by combo C") {
		t.Errorf("unexpected body: %s", rec.Body.String())
	}
}

// The Claude lane routes through handleMessagesComboFallback, which carries its
// own copy of the chain walk; a chain that only worked on /chat/completions
// would report success while the Anthropic endpoint stayed broken.
func TestComboFallbackChain_MessagesEndpoint(t *testing.T) {
	primaryServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		w.Write([]byte(`{"error":{"message":"primary unavailable"}}`))
	}))
	defer primaryServer.Close()

	fallbackServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"fallback answered"}}]}`))
	}))
	defer fallbackServer.Close()

	database, cleanup := setupChatTestDB(t)
	t.Cleanup(cleanup)

	if _, err := database.Exec(`DELETE FROM providerConnections`); err != nil {
		t.Fatalf("clear connections: %v", err)
	}
	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}
	seedConnDB(t, database, "openai", "conn-p", "sk-mock", primaryServer.URL)
	seedConnDB(t, database, "deepseek", "conn-f", "sk-mock", fallbackServer.URL)

	modelsPrimary, _ := json.Marshal([]string{"openai/gpt-4o"})
	modelsFallback, _ := json.Marshal([]string{"deepseek/deepseek-chat"})
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('c10', 'primary-combo', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(modelsPrimary))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('c20', 'fallback-combo', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(modelsFallback))

	repo := db.NewRepo(database)
	if err := repo.SetComboStrategy("primary-combo", db.ComboStrategy{
		Strategy:       "fallback",
		FallbackCombos: []string{"fallback-combo"},
	}); err != nil {
		t.Fatalf("SetComboStrategy: %v", err)
	}

	h := NewChatHandler(repo)
	req := httptest.NewRequest(http.MethodPost, "/v1/messages", strings.NewReader(`{"model":"primary-combo","messages":[{"role":"user","content":"hi"}],"max_tokens":64,"stream":false}`))
	rec := httptest.NewRecorder()
	h.HandleMessages(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 OK from fallback combo, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "fallback answered") {
		t.Errorf("unexpected body: %s", rec.Body.String())
	}
}

// A fallback chain that points back at a combo already on the path must stop
// instead of recursing. This exercises the chain resolver directly so a
// regression fails fast rather than hanging the suite on runaway recursion.
func TestComboFallbackTargets_CycleTerminates(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	t.Cleanup(cleanup)

	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}
	mA, _ := json.Marshal([]string{"openai/gpt-4o"})
	mB, _ := json.Marshal([]string{"deepseek/deepseek-chat"})
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('ca', 'combo-a', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mA))
	database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES ('cb', 'combo-b', 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`, string(mB))

	repo := db.NewRepo(database)
	if err := repo.SetComboStrategy("combo-a", db.ComboStrategy{Strategy: "fallback", FallbackCombos: []string{"combo-b"}}); err != nil {
		t.Fatalf("SetComboStrategy combo-a: %v", err)
	}
	if err := repo.SetComboStrategy("combo-b", db.ComboStrategy{Strategy: "fallback", FallbackCombos: []string{"combo-a"}}); err != nil {
		t.Fatalf("SetComboStrategy combo-b: %v", err)
	}

	h := NewChatHandler(repo)

	targets := h.fallbackComboTargets("combo-a", nil)
	if len(targets) != 1 || targets[0].name != "combo-b" {
		t.Fatalf("expected combo-a to chain to [combo-b], got %+v", targets)
	}
	if !targets[0].visited["combo-a"] || !targets[0].visited["combo-b"] {
		t.Errorf("expected visited to carry the whole path, got %v", targets[0].visited)
	}

	// From combo-b's position, combo-a is already on the path: the chain must
	// end instead of recursing back into it.
	if back := h.fallbackComboTargets("combo-b", targets[0].visited); len(back) != 0 {
		t.Fatalf("expected cycle to terminate, got %+v", back)
	}
}

// The depth guard is what keeps an accidental (acyclic) ladder of distinct
// combos from walking the request path forever; pin both sides of the boundary
// so an off-by-one cannot silently disable it.
func TestFlattenComboModels_DepthGuard(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	t.Cleanup(cleanup)

	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}

	// Index i refers to "level-i"; the leaf sits at level-len(chain)-1.
	seedChain := func(length int) {
		t.Helper()
		for i := range length {
			members := []string{"openai/gpt-4o"}
			if i < length-1 {
				members = []string{"level-" + string(rune('a'+i+1))}
			}
			raw, _ := json.Marshal(members)
			database.Exec(`INSERT INTO combos (id, name, kind, models, createdAt, updatedAt) VALUES (?, ?, 'fallback', ?, '2026-07-18T00:00:00Z', '2026-07-18T00:00:00Z')`,
				"lvl-"+string(rune('a'+i)), "level-"+string(rune('a'+i)), string(raw))
		}
	}

	h := NewChatHandler(db.NewRepo(database))

	// The root expands at depth 0 and every nested combo adds one: five combos
	// put the leaf at depth 5, the last depth the guard allows.
	seedChain(5)
	flat, err := h.flattenComboModels(context.Background(), []string{"level-a"})
	if err != nil {
		t.Fatalf("five-level chain should resolve at the depth limit: %v", err)
	}
	if len(flat) != 1 || flat[0] != "openai/gpt-4o" {
		t.Fatalf("expected the leaf from a five-level chain, got %v", flat)
	}

	// One level deeper puts the leaf at depth 6, past the cap: expansion must
	// stop with an error rather than resolve (the leaf is unreachable).
	if _, err := database.Exec(`DELETE FROM combos`); err != nil {
		t.Fatalf("clear combos: %v", err)
	}
	seedChain(6)
	if _, err := h.flattenComboModels(context.Background(), []string{"level-a"}); err == nil {
		t.Fatal("expected the depth guard to stop a six-level chain")
	}
}
