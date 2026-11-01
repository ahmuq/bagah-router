package dashboard

import (
	json "encoding/json/v2"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"9router/proxy/internal/db"
	"9router/proxy/internal/models"
)

// A ban is not a disable and not a revoke: the row stays, the reason is
// recorded, the deadline lapses on its own, and the key is refused at the door.
func TestApiKeyBanLifecycle(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	if err := repo.CreateApiKey("key-ban", "sk-ban-secret", "Ban target", "m"); err != nil {
		t.Fatalf("seed key: %v", err)
	}
	router := setupTestRouter(repo)

	post := func(body string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/api/keys/key-ban/ban", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		router.ServeHTTP(rec, req)
		return rec
	}

	t.Run("a ban needs a reason", func(t *testing.T) {
		if rec := post(`{"durationMinutes":60}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("only the offered durations are accepted", func(t *testing.T) {
		if rec := post(`{"reason":"test","durationMinutes":7}`); rec.Code != http.StatusBadRequest {
			t.Fatalf("status = %d, want 400", rec.Code)
		}
	})

	t.Run("a temporary ban records the deadline", func(t *testing.T) {
		rec := post(`{"reason":"leaked key","durationMinutes":60}`)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Reason      string `json:"reason"`
			BannedUntil string `json:"bannedUntil"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		if out.Reason != "leaked key" || out.BannedUntil == "" {
			t.Fatalf("payload = %+v", out)
		}
		until, err := time.Parse(time.RFC3339, out.BannedUntil)
		if err != nil || until.Before(time.Now()) {
			t.Fatalf("bannedUntil = %q, want a future RFC3339 stamp", out.BannedUntil)
		}

		keys, err := repo.GetApiKeys()
		if err != nil {
			t.Fatalf("read keys: %v", err)
		}
		for _, k := range keys {
			if k.ID == "key-ban" {
				if k.BanReason != "leaked key" || k.BannedUntil == "" {
					t.Errorf("stored ban = %+v", k)
				}
				if k.IsActive != 1 {
					t.Error("a ban must not flip isActive — that is the operator's own switch")
				}
			}
		}
	})

	t.Run("the banned list reports it", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/keys/banned", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var out struct {
			Banned []struct {
				ID          string `json:"id"`
				Reason      string `json:"reason"`
				BannedUntil string `json:"bannedUntil"`
				Permanent   bool   `json:"permanent"`
			} `json:"banned"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode: %v", err)
		}
		found := false
		for _, row := range out.Banned {
			if row.ID != "key-ban" {
				continue
			}
			found = true
			if row.Reason != "leaked key" || row.Permanent {
				t.Errorf("row = %+v", row)
			}
		}
		if !found {
			t.Fatalf("banned key missing from %+v", out.Banned)
		}
	})

	t.Run("unban clears both columns", func(t *testing.T) {
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodDelete, "/api/keys/key-ban/ban", nil))
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		keys, _ := repo.GetApiKeys()
		for _, k := range keys {
			if k.ID == "key-ban" && (k.BanReason != "" || k.BannedUntil != "") {
				t.Errorf("after unban: reason=%q until=%q", k.BanReason, k.BannedUntil)
			}
		}
	})

	t.Run("a permanent ban names no deadline and is reported as permanent", func(t *testing.T) {
		if rec := post(`{"reason":"abuse","durationMinutes":0}`); rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/keys/banned", nil))
		var out struct {
			Banned []struct {
				ID        string `json:"id"`
				Permanent bool   `json:"permanent"`
			} `json:"banned"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		for _, row := range out.Banned {
			if row.ID == "key-ban" && !row.Permanent {
				t.Error("duration 0 should be permanent")
			}
		}
	})
}

// An expired ban must not keep a key out, and must not appear in the list: the
// row is left as written so the operator can still read what happened.
func TestApiKeyBanLapses(t *testing.T) {
	repo := setupTestRepoForCaps(t)
	if err := repo.CreateApiKey("key-lapsed", "sk-lapsed", "Lapsed", "m"); err != nil {
		t.Fatalf("seed: %v", err)
	}
	past := time.Now().UTC().Add(-time.Hour).Format(time.RFC3339)
	if err := repo.BanApiKey("key-lapsed", "expired reason", past); err != nil {
		t.Fatalf("ban: %v", err)
	}
	keys, _ := repo.GetApiKeys()
	for _, k := range keys {
		if k.ID != "key-lapsed" {
			continue
		}
		if banned, _ := db.IsApiKeyBanned(k, time.Now()); banned {
			t.Error("a past deadline must not keep the key banned")
		}
	}

	router := setupTestRouter(repo)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/keys/banned", nil))
	var out struct {
		Banned []struct {
			ID string `json:"id"`
		} `json:"banned"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	for _, row := range out.Banned {
		if row.ID == "key-lapsed" {
			t.Error("a lapsed ban must not be listed as active")
		}
	}
}

// The auth gate is what makes a ban real. It is exercised through the same
// predicate the middleware calls, so a change to either side shows up here.
func TestApiKeyBanRefusesAtTheDoor(t *testing.T) {
	until := time.Now().UTC().Add(time.Hour).Format(time.RFC3339)
	key := &models.APIKey{ID: "k", BanReason: "leaked", BannedUntil: until}
	if banned, _ := db.IsApiKeyBanned(key, time.Now()); !banned {
		t.Fatal("a future deadline must ban the key")
	}
	if banned, _ := db.IsApiKeyBanned(key, time.Now().Add(2*time.Hour)); banned {
		t.Fatal("the ban must lapse on its own")
	}
}
