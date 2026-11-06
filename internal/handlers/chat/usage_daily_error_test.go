package chat

import (
	"context"
	json "encoding/json/v2"
	"net/http"
	"testing"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/translator"
)

// A failed call is a request the window saw and not spend. The daily rollup is
// what whole-day periods read, so it has to carry the request and the failure —
// leaving it out made a 7d success rate read 100% — while its cost and token
// totals stay at zero.
func TestLogFailureAddsRequestAndErrorToDailyRollup(t *testing.T) {
	database, cleanup := setupChatTestDB(t)
	defer cleanup()
	repo := db.NewRepo(database)
	handler := NewChatHandler(repo)

	handler.LogFailure(
		context.Background(),
		&UsageLogInfo{Provider: "openai", Model: "gpt-test", ConnectionID: "conn-1", Endpoint: "/v1/chat/completions"},
		&translator.OpenAIUsage{PromptTokens: 7},
		&upstreamError{StatusCode: http.StatusInternalServerError, Body: []byte(`{"error":{"message":"boom"}}`)},
		42,
		[]byte(`{"model":"gpt-test","messages":[{"role":"user","content":"hello"}]}`),
		nil,
	)

	raw, err := repo.GetUsageDaily(time.Now().UTC().Format("2006-01-02"))
	if err != nil {
		t.Fatalf("read daily rollup: %v", err)
	}
	var data map[string]any
	if err := json.Unmarshal([]byte(raw), &data); err != nil {
		t.Fatalf("decode daily rollup: %v", err)
	}
	if got := getJSONInt(data, "requests"); got != 1 {
		t.Errorf("daily requests = %d, want 1", got)
	}
	if got := getJSONInt(data, "errors"); got != 1 {
		t.Errorf("daily errors = %d, want 1", got)
	}
	if got := getJSONFloat(data, "cost"); got != 0 {
		t.Errorf("daily cost = %v, want 0: a failed call bills nothing", got)
	}
	byProvider := getJSONMap(data, "byProvider")
	if got := getJSONInt(getJSONMap(byProvider, "openai"), "errors"); got != 1 {
		t.Errorf("byProvider[openai].errors = %d, want 1", got)
	}
}
