package dashboard

import (
	"crypto/rand"
	"encoding/hex"
	"io"
	"net/http"
	"sort"
	"strings"
	"time"

	json "encoding/json/v2"

	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/models"
)

/*
Share links are enrollment links: a recipient opens /share/<code> and receives
one API key plus the gateway's base URL, so a new client can be onboarded
without mailing the secret by hand.

The link is a bearer capability, so the rules that keep it from becoming a
permanent leak are explicit: every link has an expiry (7 days by default, 30 at
most), can be revoked at any moment, and stops answering the moment its key is
disabled or deleted. The code carries 128 bits of randomness, which is what makes
a public endpoint that hands out a key defensible — there is nothing to guess.
*/
const (
	shareLinksScope    = "shareLinks"
	shareDefaultHours  = 168
	shareMaxHours      = 720
	shareCodeBytes     = 16
	shareStatusActive  = "active"
	shareStatusExpired = "expired"
	shareStatusRevoked = "revoked"
	shareStatusKeyOff  = "key_disabled"
)

type shareLink struct {
	Code      string `json:"code"`
	KeyID     string `json:"keyId"`
	Label     string `json:"label"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
	RevokedAt string `json:"revokedAt,omitempty"`
}

func shareStatus(link shareLink, now time.Time) string {
	if link.RevokedAt != "" {
		return shareStatusRevoked
	}
	if link.ExpiresAt != "" {
		if expires, err := time.Parse(time.RFC3339, link.ExpiresAt); err == nil && !expires.After(now) {
			return shareStatusExpired
		}
	}
	return shareStatusActive
}

func newShareCode() (string, error) {
	buf := make([]byte, shareCodeBytes)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(buf), nil
}

// shareKey returns the stored key a link points at, if it still exists.
func (h *DashboardHandler) shareKey(keyID string) (models.APIKey, bool) {
	keys, err := h.Repo.GetApiKeys()
	if err != nil {
		return models.APIKey{}, false
	}
	for _, key := range keys {
		if key != nil && key.ID == keyID {
			return *key, true
		}
	}
	return models.APIKey{}, false
}

// HandleListShareLinks handles GET /api/share-links.
func (h *DashboardHandler) HandleListShareLinks(w http.ResponseWriter, r *http.Request) {
	rows, err := h.Repo.GetKVScope(shareLinksScope)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now()
	links := make([]map[string]any, 0, len(rows))
	for _, raw := range rows {
		var link shareLink
		if err := json.Unmarshal([]byte(raw), &link); err != nil || link.Code == "" {
			continue
		}
		entry := map[string]any{
			"code":      link.Code,
			"keyId":     link.KeyID,
			"label":     link.Label,
			"createdAt": link.CreatedAt,
			"expiresAt": link.ExpiresAt,
			"status":    shareStatus(link, now),
			"url":       "/share/" + link.Code,
		}
		if key, ok := h.shareKey(link.KeyID); ok {
			entry["keyName"] = stringOrEmpty(key.Name)
			entry["keyDisplay"] = stringOrEmpty(key.KeyDisplay)
			if key.IsActive == 0 && entry["status"] == shareStatusActive {
				entry["status"] = shareStatusKeyOff
			}
		} else {
			entry["keyName"] = ""
			entry["keyDisplay"] = ""
			if entry["status"] == shareStatusActive {
				entry["status"] = shareStatusKeyOff
			}
		}
		links = append(links, entry)
	}
	sort.Slice(links, func(i, j int) bool {
		return links[i]["createdAt"].(string) > links[j]["createdAt"].(string)
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"links": links})
}

// HandleCreateShareLink handles POST /api/share-links.
func (h *DashboardHandler) HandleCreateShareLink(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	defer r.Body.Close()

	var payload struct {
		KeyID          string `json:"keyId"`
		Label          string `json:"label"`
		ExpiresInHours int    `json:"expiresInHours"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	key, ok := h.shareKey(strings.TrimSpace(payload.KeyID))
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "unknown key")
		return
	}
	if key.IsActive == 0 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "that key is disabled; enable it before sharing")
		return
	}
	hours := payload.ExpiresInHours
	if hours <= 0 {
		hours = shareDefaultHours
	}
	if hours > shareMaxHours {
		hours = shareMaxHours
	}
	code, err := newShareCode()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to create share code")
		return
	}
	now := time.Now().UTC()
	link := shareLink{
		Code:      code,
		KeyID:     key.ID,
		Label:     strings.TrimSpace(payload.Label),
		CreatedAt: now.Format(time.RFC3339),
		ExpiresAt: now.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339),
	}
	stored, err := json.Marshal(link)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to marshal link")
		return
	}
	if err := h.Repo.SetKV(shareLinksScope, code, string(stored)); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"code":      code,
		"url":       "/share/" + code,
		"expiresAt": link.ExpiresAt,
		"keyName":   stringOrEmpty(key.Name),
	})
}

// HandleRevokeShareLink handles DELETE /api/share-links/{code}.
func (h *DashboardHandler) HandleRevokeShareLink(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	if code == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "code is required")
		return
	}
	rows, err := h.Repo.GetKVScope(shareLinksScope)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	raw, ok := rows[code]
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "share link not found")
		return
	}
	var link shareLink
	if err := json.Unmarshal([]byte(raw), &link); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "stored link is unreadable")
		return
	}
	link.RevokedAt = time.Now().UTC().Format(time.RFC3339)
	stored, err := json.Marshal(link)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to marshal link")
		return
	}
	if err := h.Repo.SetKV(shareLinksScope, code, string(stored)); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "revoked": true})
}

// HandlePublicShareLink handles GET /api/share-links/public/{code}.
//
// Public on purpose: the recipient has no dashboard session. The response is the
// enrollment itself — the key, its label and the base URL — so every refusal is
// explicit rather than an empty 200 that a client could mistake for a working
// link.
func (h *DashboardHandler) HandlePublicShareLink(w http.ResponseWriter, r *http.Request) {
	code := strings.TrimSpace(r.PathValue("code"))
	rows, err := h.Repo.GetKVScope(shareLinksScope)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "share links unavailable")
		return
	}
	raw, ok := rows[code]
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "link_not_found")
		return
	}
	var link shareLink
	if err := json.Unmarshal([]byte(raw), &link); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "link_unreadable")
		return
	}
	switch shareStatus(link, time.Now()) {
	case shareStatusRevoked:
		handlerutil.WriteJSONError(w, http.StatusGone, "link_revoked")
		return
	case shareStatusExpired:
		handlerutil.WriteJSONError(w, http.StatusGone, "link_expired")
		return
	}
	key, ok := h.shareKey(link.KeyID)
	if !ok {
		handlerutil.WriteJSONError(w, http.StatusForbidden, "key_unavailable")
		return
	}
	if key.IsActive == 0 {
		handlerutil.WriteJSONError(w, http.StatusForbidden, "link_disabled")
		return
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = strings.TrimSpace(strings.Split(proto, ",")[0])
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"label":     link.Label,
		"expiresAt": link.ExpiresAt,
		"keyName":   stringOrEmpty(key.Name),
		"key":       key.Key,
		"baseUrl":   scheme + "://" + r.Host,
	})
}

