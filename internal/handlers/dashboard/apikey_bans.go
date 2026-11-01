package dashboard

import (
	"io"
	"net/http"
	"strings"
	"time"

	json "encoding/json/v2"

	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/keikey"
)

// banDurationChoices is the set of durations the dashboard offers, mirrored
// here because the route rejects anything else: a choice the UI shows but the
// server refuses is a button that always fails. Minutes are whole; 0 means
// permanent.
var banDurationChoices = []int{60, 6 * 60, 12 * 60, 24 * 60, 7 * 24 * 60, 0}

// HandleBanApiKey handles POST /api/keys/{id}/ban.
//
// A ban is deliberately not a disable and not a revoke:
//
//   - disable flips `isActive`, the operator's own switch, and is reversible
//     without a trace of why;
//   - revoke deletes the row, losing the usage history attached to it;
//   - a ban keeps the row, records WHY and (optionally) until when, and refuses
//     the key at the door. It lapses on its own, and an unban leaves an audit
//     row naming the reason.
//
// Body: {"reason": "...", "durationMinutes": 60}. Omit durationMinutes (or send
// 0) for a permanent ban.
func (h *DashboardHandler) HandleBanApiKey(w http.ResponseWriter, r *http.Request) {
	id := getURLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "key id is required")
		return
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	defer r.Body.Close()

	var req struct {
		Reason          string `json:"reason"`
		DurationMinutes int    `json:"durationMinutes"`
	}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &req); err != nil {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
			return
		}
	}

	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "a ban needs a reason")
		return
	}
	if !isBanDuration(req.DurationMinutes) {
		handlerutil.WriteJSONError(w, http.StatusBadRequest,
			"unsupported ban duration; choose 60, 360, 720, 1440 or 10080 minutes, or 0 for permanent")
		return
	}

	until := ""
	if req.DurationMinutes > 0 {
		until = time.Now().UTC().Add(time.Duration(req.DurationMinutes) * time.Minute).Format(time.RFC3339)
	}

	keys, err := h.Repo.GetApiKeys()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	found := false
	for _, k := range keys {
		if k != nil && k.ID == id {
			found = true
			break
		}
	}
	if !found {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "key not found")
		return
	}

	if err := h.Repo.BanApiKey(id, reason, until); err != nil {
		h.recordAudit(r, "api_key.ban_failed", id, map[string]any{"reason": reason, "error": err.Error()})
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// The auth cache holds a verified key for a few seconds; a ban must not wait
	// for that window to expire before it refuses traffic.
	invalidateKeyAuthCache(id)
	h.recordAudit(r, "api_key.banned", id, map[string]any{
		"reason":    reason,
		"until":     until,
		"permanent": until == "",
	})

	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"id":          id,
		"reason":      reason,
		"bannedUntil": until,
	})
}

// HandleUnbanApiKey handles DELETE /api/keys/{id}/ban.
func (h *DashboardHandler) HandleUnbanApiKey(w http.ResponseWriter, r *http.Request) {
	id := getURLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "key id is required")
		return
	}
	reason := ""
	if keys, err := h.Repo.GetApiKeys(); err == nil {
		for _, k := range keys {
			if k != nil && k.ID == id {
				reason = k.BanReason
				break
			}
		}
	}
	if err := h.Repo.UnbanApiKey(id); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	invalidateKeyAuthCache(id)
	h.recordAudit(r, "api_key.unbanned", id, map[string]any{"previousReason": reason})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "id": id})
}

// HandleListBannedKeys handles GET /api/keys/banned.
//
// The list answers "who is blocked right now and why" — the surface an operator
// needs after a leak, when banning is the reaction and remembering which keys
// were banned is not. Expired bans are excluded: the door already opened for
// them, so listing them would report a block that is not in force.
func (h *DashboardHandler) HandleListBannedKeys(w http.ResponseWriter, r *http.Request) {
	keys, err := h.Repo.GetApiKeys()
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	now := time.Now()
	type bannedRow struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		KeyDisplay  string `json:"keyDisplay"`
		Reason      string `json:"reason"`
		BannedUntil string `json:"bannedUntil"`
		Permanent   bool   `json:"permanent"`
	}
	out := make([]bannedRow, 0, len(keys))
	for _, k := range keys {
		if k == nil {
			continue
		}
		banned, until := db.IsApiKeyBanned(k, now)
		if !banned {
			continue
		}
		name := ""
		if k.Name != nil {
			name = *k.Name
		}
		display := ""
		if k.KeyDisplay != nil {
			display = *k.KeyDisplay
		}
		out = append(out, bannedRow{
			ID: k.ID, Name: name, KeyDisplay: display,
			Reason: k.BanReason, BannedUntil: until, Permanent: until == "",
		})
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"banned": out})
}

// isBanDuration reports whether a duration is one the route offers. 0 is the
// permanent choice.
func isBanDuration(minutes int) bool {
	for _, choice := range banDurationChoices {
		if choice == minutes {
			return true
		}
	}
	return minutes == 0
}

// invalidateKeyAuthCache drops the cached verification of a key whose ban state
// just changed. The middleware caches a verified row for a few seconds, and a
// ban has to take effect now rather than when that window closes.
func invalidateKeyAuthCache(keyID string) {
	keikey.DefaultAuthCache().InvalidateByID(keyID)
}
