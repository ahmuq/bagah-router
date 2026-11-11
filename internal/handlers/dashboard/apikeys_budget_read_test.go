package dashboard

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	json "encoding/json/v2"

	"9router/proxy/internal/handlerutil"
)

// ensureUsageHistory creates the ledger table the dashboard fixture omits; the
// budget read sums exactly these columns.
func ensureUsageHistory(t *testing.T, h *DashboardHandler) {
	t.Helper()
	if _, err := h.Repo.RawDB().Exec(`CREATE TABLE IF NOT EXISTS usageHistory (
		id INTEGER PRIMARY KEY AUTOINCREMENT,
		timestamp TEXT NOT NULL,
		provider TEXT,
		model TEXT,
		connectionId TEXT,
		apiKey TEXT,
		clientKey TEXT,
		promptTokens INTEGER DEFAULT 0,
		completionTokens INTEGER DEFAULT 0,
		cost REAL DEFAULT 0,
		tokens TEXT
	)`); err != nil {
		t.Fatalf("create usageHistory: %v", err)
	}
}

// seedBudgetSpend writes one usageHistory row attributed to rawKey's masked
// form, which is how the request path attributes spend.
func seedBudgetSpend(t *testing.T, h *DashboardHandler, rawKey string, costUSD float64, prompt, completion int) {
	t.Helper()
	if _, err := h.Repo.RawDB().Exec(
		`INSERT INTO usageHistory (timestamp, provider, model, connectionId, apiKey, clientKey, promptTokens, completionTokens, cost, tokens)
		 VALUES (?, 'p', 'm', 'c', ?, ?, ?, ?, ?, '{}')`,
		time.Now().UTC().Format(time.RFC3339), rawKey, handlerutil.MaskAPIKey(rawKey), prompt, completion, costUSD,
	); err != nil {
		t.Fatalf("seed spend: %v", err)
	}
}

func setKeyBudget(t *testing.T, h *DashboardHandler, id string, setSQL string, args ...any) {
	t.Helper()
	if _, err := h.Repo.RawDB().Exec(`UPDATE apiKeys SET `+setSQL+` WHERE id = ?`, append(args, id)...); err != nil {
		t.Fatalf("set key budget: %v", err)
	}
}

func readBudget(t *testing.T, h *DashboardHandler, id string) (int, map[string]any) {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/keys/"+id+"/budget", nil)
	req.SetPathValue("id", id)
	h.HandleGetApiKeyBudget(rec, req)
	var body map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &body)
	return rec.Code, body
}

func TestApiKeyBudgetRead(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := &DashboardHandler{Repo: repo}
	ensureUsageHistory(t, h)

	if err := repo.CreateApiKey("k-unarmed", "sk-unarmed-123456", "unarmed", ""); err != nil {
		t.Fatalf("create unarmed: %v", err)
	}
	if err := repo.CreateApiKey("k-armed", "sk-armed-12345678", "armed", ""); err != nil {
		t.Fatalf("create armed: %v", err)
	}
	// $2.50 of a $10 daily budget, alerted from 20%: this row must read "warning"
	// while still reporting headroom.
	setKeyBudget(t, h, "k-armed", "limitMicros = ?, budgetPeriod = 'daily', alertPct = 20, hardCutoff = 1", int64(10_000_000))
	seedBudgetSpend(t, h, "sk-armed-12345678", 2.5, 1000, 500)

	t.Run("unarmed key reports ok with no measured spend", func(t *testing.T) {
		code, body := readBudget(t, h, "k-unarmed")
		if code != http.StatusOK {
			t.Fatalf("status = %d, body=%v", code, body)
		}
		if body["armed"] != false {
			t.Errorf("armed = %v, want false", body["armed"])
		}
		if body["status"] != "ok" {
			t.Errorf("status = %v, want ok (an unarmed key is never refused)", body["status"])
		}
		if body["spentMicros"] != float64(0) {
			t.Errorf("spentMicros = %v, want 0 (no read for an unarmed key)", body["spentMicros"])
		}
	})

	t.Run("spend over the alert threshold but under the ceiling", func(t *testing.T) {
		code, body := readBudget(t, h, "k-armed")
		if code != http.StatusOK {
			t.Fatalf("status = %d, body=%v", code, body)
		}
		if body["status"] != "warning" {
			t.Errorf("status = %v, want warning", body["status"])
		}
		if body["spentMicros"] != float64(2_500_000) {
			t.Errorf("spentMicros = %v, want 2500000", body["spentMicros"])
		}
		if body["remainingMicros"] != float64(7_500_000) {
			t.Errorf("remainingMicros = %v, want 7500000", body["remainingMicros"])
		}
		if body["spentTokens"] != float64(1500) {
			t.Errorf("spentTokens = %v, want 1500", body["spentTokens"])
		}
		if body["resetAt"] == "" {
			t.Error("a daily budget must report when the window rolls")
		}
	})

	t.Run("ceiling reached with a hard cutoff reads exhausted", func(t *testing.T) {
		seedBudgetSpend(t, h, "sk-armed-12345678", 7.5, 0, 0)
		code, body := readBudget(t, h, "k-armed")
		if code != http.StatusOK {
			t.Fatalf("status = %d, body=%v", code, body)
		}
		if body["status"] != "exhausted" {
			t.Errorf("status = %v, want exhausted", body["status"])
		}
		if body["remainingMicros"] != float64(0) {
			t.Errorf("remainingMicros = %v, want 0", body["remainingMicros"])
		}
	})

	t.Run("soft cutoff reports a warning, not a refusal", func(t *testing.T) {
		setKeyBudget(t, h, "k-armed", "hardCutoff = 0")
		_, body := readBudget(t, h, "k-armed")
		if body["status"] != "warning" {
			t.Errorf("status = %v, want warning (a soft cutoff keeps serving)", body["status"])
		}
	})

	t.Run("unknown key is a 404", func(t *testing.T) {
		code, _ := readBudget(t, h, "nope")
		if code != http.StatusNotFound {
			t.Errorf("status = %d, want 404", code)
		}
	})
}

// A hashed key row cannot be attributed in the ledger, and reporting zero spend
// would read as "fresh key" for one that has spent its budget.
func TestApiKeyBudgetHashedRowReportsTheGap(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := &DashboardHandler{Repo: repo}
	ensureUsageHistory(t, h)

	if err := repo.CreateApiKey("k-hashed", "sk-hashed-1234567", "hashed", ""); err != nil {
		t.Fatalf("create: %v", err)
	}
	setKeyBudget(t, h, "k-hashed", "limitMicros = 1000000, budgetPeriod = 'daily', hardCutoff = 1")
	// A hashed row's key column holds the sentinel rather than a secret, which
	// is what IsHashedKeyRow recognises.
	if _, err := repo.RawDB().Exec(`UPDATE apiKeys SET keyHash = 'argon2id$hash', key = ? WHERE id = 'k-hashed'`,
		"\x00argon2id:lookup"); err != nil {
		t.Fatalf("hash row: %v", err)
	}

	code, body := readBudget(t, h, "k-hashed")
	if code != http.StatusOK {
		t.Fatalf("status = %d, body=%v", code, body)
	}
	if note, _ := body["note"].(string); note == "" {
		t.Error("a hashed row must say the spend is not measured")
	}
}
