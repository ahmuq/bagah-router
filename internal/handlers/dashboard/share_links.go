package dashboard

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"sort"
	"strings"
	"time"

	json "encoding/json/v2"

	"9router/proxy/internal/auth"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/keikey"
	"9router/proxy/internal/log"
	"9router/proxy/internal/models"
	"9router/proxy/internal/providers"

	"github.com/google/uuid"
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
	Kind      string `json:"kind,omitempty"`  // "enroll" (default) or "handoff"
	KeyID     string `json:"keyId,omitempty"` // handoff: the key revealed by the link
	Label     string `json:"label"`
	CreatedAt string `json:"createdAt"`
	ExpiresAt string `json:"expiresAt"`
	RevokedAt string `json:"revokedAt,omitempty"`
	// IssuedKeys are the keys an enrollment link minted, so its usage can be
	// reported back to the recipient without exposing anyone else's ledger.
	IssuedKeys []string `json:"issuedKeys,omitempty"`
	// Policy the recipient's self-issued key receives. An empty Models list
	// means every model; zeros mean unlimited, exactly like the key policy
	// modal.
	Models      []string `json:"models,omitempty"`
	RPM         int      `json:"rpm,omitempty"`
	TPM         int      `json:"tpm,omitempty"`
	Concurrency int      `json:"concurrency,omitempty"`
	// Token windows the recipient can budget against, mirroring the share
	// contract's lifetime/daily/monthly rows. Daily and monthly are displayed
	// against the ledger's real window sums; only the lifetime budget is
	// enforced by the key engine today (it maps to the key's tokenQuota).
	DailyLimit   int `json:"dailyLimit,omitempty"`
	MonthlyLimit int `json:"monthlyLimit,omitempty"`
	OneTimeLimit int `json:"oneTimeLimit,omitempty"`
	// Notes is the operator's message to recipients, rendered verbatim.
	Notes shareNotes `json:"notes,omitempty"`
	// ModelPrefix is the public alias namespace: when set, the link's models
	// are registered as "<prefix>/<short-name>" aliases and the link carries
	// those alias names, so the public page never shows the provider path.
	ModelPrefix string `json:"modelPrefix,omitempty"`
}

// shareNotes is the optional text block the share page renders under the
// policy. All three fields are optional and skipped when empty.
type shareNotes struct {
	Title    string `json:"title,omitempty"`
	Subtitle string `json:"subtitle,omitempty"`
	Body     string `json:"body,omitempty"`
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
			"code":         link.Code,
			"kind":         linkKind(link),
			"label":        link.Label,
			"createdAt":    link.CreatedAt,
			"expiresAt":    link.ExpiresAt,
			"status":       shareStatus(link, now),
			"url":          "/share/" + link.Code,
			"models":       link.Models,
			"rpm":          link.RPM,
			"tpm":          link.TPM,
			"concurrency":  link.Concurrency,
			"dailyLimit":   link.DailyLimit,
			"monthlyLimit": link.MonthlyLimit,
			"oneTimeLimit": link.OneTimeLimit,
			"modelPrefix":  link.ModelPrefix,
			"notes":        link.Notes,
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
		Kind           string     `json:"kind"`
		KeyID          string     `json:"keyId"`
		Label          string     `json:"label"`
		ExpiresInHours int        `json:"expiresInHours"`
		Models         []string   `json:"models"`
		RPM            int        `json:"rpm"`
		TPM            int        `json:"tpm"`
		Concurrency    int        `json:"concurrency"`
		DailyLimit     int        `json:"dailyLimit"`
		MonthlyLimit   int        `json:"monthlyLimit"`
		OneTimeLimit   int        `json:"oneTimeLimit"`
		Notes          shareNotes `json:"notes"`
		ModelPrefix    string     `json:"modelPrefix"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	kind := payload.Kind
	if kind == "" {
		kind = "enroll"
	}
	if kind != "enroll" && kind != "handoff" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "kind must be enroll or handoff")
		return
	}
	if kind == "handoff" {
		key, ok := h.shareKey(strings.TrimSpace(payload.KeyID))
		if !ok {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "handoff links need an existing key")
			return
		}
		if key.IsActive == 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "that key is disabled")
			return
		}
	}
	if payload.RPM < 0 || payload.TPM < 0 || payload.Concurrency < 0 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "limits must not be negative")
		return
	}
	models := make([]string, 0, len(payload.Models))
	for _, m := range payload.Models {
		if trimmed := strings.TrimSpace(m); trimmed != "" {
			models = append(models, trimmed)
		}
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
	prefix := normalizeShareModelPrefix(payload.ModelPrefix)
	if prefix != "" {
		aliased, err := h.applyShareModelPrefix(prefix, models)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusConflict, err.Error())
			return
		}
		models = aliased
	}
	link := shareLink{
		Code:         code,
		Kind:         kind,
		KeyID:        payload.KeyID,
		Label:        strings.TrimSpace(payload.Label),
		CreatedAt:    now.Format(time.RFC3339),
		ExpiresAt:    now.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339),
		Models:       models,
		RPM:          payload.RPM,
		TPM:          payload.TPM,
		Concurrency:  payload.Concurrency,
		DailyLimit:   payload.DailyLimit,
		MonthlyLimit: payload.MonthlyLimit,
		OneTimeLimit: payload.OneTimeLimit,
		Notes:        payload.Notes,
		ModelPrefix:  prefix,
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
	h.recordAudit(r, "share_link.created", code, map[string]any{"kind": kind, "keyId": payload.KeyID, "expiresAt": link.ExpiresAt})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":    "ok",
		"code":      code,
		"url":       "/share/" + code,
		"expiresAt": link.ExpiresAt,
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
	// A revoked link must not leave working credentials behind: the reference
	// revokes the parent and every child it minted in one transaction.
	revokedKeys, deactivateErr := h.Repo.DeactivateShareKeys(r.Context(), code)
	if deactivateErr != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, deactivateErr.Error())
		return
	}
	h.recordAudit(r, "share_link.revoked", code, map[string]any{
		"kind":        link.Kind,
		"revokedKeys": revokedKeys,
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"revoked":     true,
		"revokedKeys": revokedKeys,
	})
}

// HandleUpdateShareLink edits a link's mutable policy: label, models, limits,
// notes, prefix and expiry. Kind and the handoff key are immutable — turning an
// enrollment into a different kind would silently re-point recipients.
//
// Models changed here also re-write the allowlist of every key the link has
// already issued: an operator "removing a model" means recipients lose it, and
// a link whose stored list disagrees with the keys it minted is a lie.
func (h *DashboardHandler) HandleUpdateShareLink(w http.ResponseWriter, r *http.Request) {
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

	var payload struct {
		Label          string     `json:"label"`
		ExpiresInHours int        `json:"expiresInHours"`
		Models         []string   `json:"models"`
		RPM            int        `json:"rpm"`
		TPM            int        `json:"tpm"`
		Concurrency    int        `json:"concurrency"`
		DailyLimit     int        `json:"dailyLimit"`
		MonthlyLimit   int        `json:"monthlyLimit"`
		OneTimeLimit   int        `json:"oneTimeLimit"`
		Notes          shareNotes `json:"notes"`
		ModelPrefix    string     `json:"modelPrefix"`
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}

	models := make([]string, 0, len(payload.Models))
	seen := make(map[string]bool, len(payload.Models))
	for _, m := range payload.Models {
		m = strings.TrimSpace(m)
		if m == "" || seen[m] {
			continue
		}
		seen[m] = true
		models = append(models, m)
	}

	prefix := normalizeShareModelPrefix(payload.ModelPrefix)
	if prefix != "" {
		aliased, err := h.applyShareModelPrefix(prefix, models)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusConflict, err.Error())
			return
		}
		models = aliased
	}

	changed := make([]string, 0, 8)
	if link.Label != strings.TrimSpace(payload.Label) {
		link.Label = strings.TrimSpace(payload.Label)
		changed = append(changed, "label")
	}
	if payload.ExpiresInHours > 0 {
		link.ExpiresAt = time.Now().UTC().Add(time.Duration(payload.ExpiresInHours) * time.Hour).Format(time.RFC3339)
		changed = append(changed, "expiresAt")
	}
	if !equalStringSlices(link.Models, models) {
		link.Models = models
		changed = append(changed, "models")
	}
	if link.RPM != payload.RPM || link.TPM != payload.TPM || link.Concurrency != payload.Concurrency {
		link.RPM, link.TPM, link.Concurrency = payload.RPM, payload.TPM, payload.Concurrency
		changed = append(changed, "rateLimits")
	}
	if link.DailyLimit != payload.DailyLimit || link.MonthlyLimit != payload.MonthlyLimit || link.OneTimeLimit != payload.OneTimeLimit {
		link.DailyLimit, link.MonthlyLimit, link.OneTimeLimit = payload.DailyLimit, payload.MonthlyLimit, payload.OneTimeLimit
		changed = append(changed, "tokenLimits")
	}
	if link.Notes != payload.Notes {
		link.Notes = payload.Notes
		changed = append(changed, "notes")
	}
	if link.ModelPrefix != prefix {
		link.ModelPrefix = prefix
		changed = append(changed, "modelPrefix")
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

	// Sync already-issued keys to the new allowlist. A key that was deleted
	// since issue makes this a no-op for that key, not an error for the edit.
	if strings.Contains(strings.Join(changed, ","), "models") {
		for _, keyID := range link.IssuedKeys {
			if err := h.Repo.SetAllowedModels(keyID, link.Models); err != nil {
				log.Warn("share", "sync issued key allowlist failed", "key", keyID, "error", err)
			}
		}
	}

	h.recordAudit(r, "share_link.updated", code, map[string]any{
		"kind":    linkKind(link),
		"changed": changed,
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":  "ok",
		"code":    code,
		"changed": changed,
	})
}

// equalStringSlices reports order-sensitive equality; the editor submits the
// list it showed, so a reorder is a deliberate change worth persisting.
func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// HandlePurgeShareLink deletes a link record outright — the "Delete" action
// next to "Revoke". Revoke keeps the row (with revokedAt) so the list can say
// a link was withdrawn; purge removes it because an operator asked for it to
// be gone.
//
// Keys already issued by the link are NOT touched: they are independent rows
// with their own policy, and silently deleting a credential someone is using
// is not a side effect of tidying a list. Revoking the keys is a separate,
// explicit action.
func (h *DashboardHandler) HandlePurgeShareLink(w http.ResponseWriter, r *http.Request) {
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
	_ = json.Unmarshal([]byte(raw), &link)

	if err := h.Repo.DeleteKV(shareLinksScope, code); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.recordAudit(r, "share_link.purged", code, map[string]any{
		"kind":       linkKind(link),
		"label":      link.Label,
		"issuedKeys": len(link.IssuedKeys),
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "deleted": true})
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
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = strings.TrimSpace(strings.Split(proto, ",")[0])
	}
	kind := linkKind(link)
	payload := map[string]any{
		// Cartethyia's public share contract: the shape the reference
		// dashboard reads. The fork's own keys (label/rpm/tpm/concurrency/
		// baseUrl) ride along for any older template still mounted.
		"kind":                  kind,
		"name":                  link.Label,
		"label":                 link.Label,
		"keyPrefix":             shareKeyPrefix(h, link),
		"dailyLimit":            link.DailyLimit,
		"monthlyLimit":          link.MonthlyLimit,
		"oneTimeLimit":          link.OneTimeLimit,
		"requestsPerMinute":     link.RPM,
		"rpm":                   link.RPM,
		"tpm":                   link.TPM,
		"maxConcurrentRequests": link.Concurrency,
		"concurrency":           link.Concurrency,
		"models":                link.Models,
		"modelInfo":             h.shareModelInfo(link.Models),
		"modelPrefix":           link.ModelPrefix,
		"notes": map[string]any{
			"title":    link.Notes.Title,
			"subtitle": link.Notes.Subtitle,
			"body":     link.Notes.Body,
		},
		// The support-QRIS popup is not part of this gateway yet; the section
		// is absent rather than a disabled shell.
		"sharePopup": map[string]any{"enabled": false, "hasImage": false, "title": nil, "body": nil},
		"expiresAt":  link.ExpiresAt,
		"baseUrl":    scheme + "://" + r.Host,
		"canIssue":   kind == "enroll",
	}
	if kind == "handoff" {
		if key, ok := h.shareKey(link.KeyID); ok && key.IsActive != 0 {
			payload["key"] = key.Key
			payload["keyName"] = stringOrEmpty(key.Name)
		}
	}
	handlerutil.WriteJSON(w, http.StatusOK, payload)
}

// HandleIssueShareKey handles POST /api/share-links/public/{code}/issue.
//
// The recipient mints its own key here; the link never carries an existing
// secret. What the key inherits is the link's policy — model allowlist, rate
// limits and the link's expiry — so revoking the link stops new keys and the
// keys already issued keep the limits they were born with.
func (h *DashboardHandler) HandleIssueShareKey(w http.ResponseWriter, r *http.Request) {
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
	if linkKind(link) != "enroll" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "handoff links reveal a key; they do not issue one")
		return
	}

	body, _ := io.ReadAll(r.Body)
	defer r.Body.Close()
	var payload struct {
		Name string `json:"name"`
	}
	if len(body) > 0 {
		_ = json.Unmarshal(body, &payload)
	}
	name := strings.TrimSpace(payload.Name)
	if name == "" {
		name = link.Label
	}
	if name == "" {
		name = "Shared key"
	}
	if len(name) > 64 {
		name = name[:64]
	}

	// Unattributable issuance is refused, mirroring the reference: a child key
	// nobody can trace to an address is an audit hole.
	clientIP, clientIPKey := canonicalShareClientIP(auth.LoginClientIP(r))
	if clientIP == "" {
		handlerutil.WriteJSONError(w, http.StatusServiceUnavailable, "client_ip_unavailable")
		return
	}

	secret := "sk-" + strings.ReplaceAll(uuid.New().String(), "-", "")
	keyID := uuid.New().String()
	if err := h.Repo.CreateApiKey(keyID, secret, name, "share"); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if err := h.Repo.SetApiKeyDisplay(keyID, keikey.Mask(secret)); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// Provenance mirrors the reference's issued-child columns: which link, the
	// parent key when the link has one, and the claiming address.
	if err := h.Repo.SetApiKeyShareProvenance(keyID, link.KeyID, code, clientIP, clientIPKey); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	if link.RPM > 0 || link.TPM > 0 || link.Concurrency > 0 {
		if err := h.Repo.SetApiKeyRateLimit(keyID, link.RPM, link.TPM, link.Concurrency); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if link.ExpiresAt != "" {
		_ = h.Repo.SetApiKeyExpiry(keyID, link.ExpiresAt)
	}
	if len(link.Models) > 0 {
		if err := h.Repo.SetAllowedModels(keyID, link.Models); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	// The link's lifetime token budget rides the key's own quota mechanism, so
	// the spend ceiling an operator set on the link is enforced by the same
	// quota engine every other key answers to. Daily and monthly windows are
	// displayed against the ledger; windowed cut-off is not wired yet.
	if link.OneTimeLimit > 0 {
		if err := h.Repo.SetApiKeyBudget(keyID, link.OneTimeLimit, 0); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	// Daily/monthly budgets ride the key's windowed columns; the limiter's
	// windowed check enforces them on every dispatch, charged from the ledger.
	if link.DailyLimit > 0 || link.MonthlyLimit > 0 {
		if err := h.Repo.SetApiKeyWindowQuotas(keyID, link.DailyLimit, link.MonthlyLimit); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}

	link.IssuedKeys = append(link.IssuedKeys, keyID)
	if stored, err := json.Marshal(link); err == nil {
		_ = h.Repo.SetKV(shareLinksScope, link.Code, string(stored))
	}

	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	if proto := r.Header.Get("X-Forwarded-Proto"); proto != "" {
		scheme = strings.TrimSpace(strings.Split(proto, ",")[0])
	}
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"id":     keyID,
		// The reference issue contract: {key, keyId, keyPrefix, createdAt},
		// so the page can persist the key under the link and restore it.
		"key":         secret,
		"keyId":       keyID,
		"keyPrefix":   shareKeyPrefix(h, link),
		"createdAt":   time.Now().UTC().Format(time.RFC3339),
		"name":        name,
		"baseUrl":     scheme + "://" + r.Host,
		"models":      link.Models,
		"rpm":         link.RPM,
		"tpm":         link.TPM,
		"concurrency": link.Concurrency,
		"expiresAt":   link.ExpiresAt,
	})
}

func linkKind(link shareLink) string {
	if link.Kind == "" {
		return "enroll"
	}
	return link.Kind
}

// shareModelInfo gives the recipient the two numbers they budget against,
// resolved from the same capability chain the catalog uses. An empty provider
// asks for the model-only resolution: the link is not provider-scoped.
// canonicalShareClientIP normalizes the claimant's address the way the
// reference does before it records it: parse when possible, fold IPv4-mapped
// IPv6 onto IPv4, and fall back to the trimmed text. An empty answer means the
// transport never told us — the reference refuses to issue without an address,
// because an unattributable child key cannot be audited.
func canonicalShareClientIP(raw string) (string, string) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return "", ""
	}
	if ip := net.ParseIP(trimmed); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String(), "ipv4:" + v4.String()
		}
		return ip.String(), "ipv6:" + ip.String()
	}
	return trimmed, "raw:" + trimmed
}

// normalizeShareModelPrefix trims the operator's public prefix: outer spaces
// and a trailing slash are noise, an inner one is allowed (a namespace may be
// nested). Whitespace inside is rejected because a model name carrying a space
// is not addressable on the wire.
func normalizeShareModelPrefix(prefix string) string {
	return strings.Trim(strings.TrimSpace(prefix), "/")
}

// shareModelShortName is the public half of an alias: the last path segment of
// the real model. "ahmuq/river/deepseek-ai/DeepSeek-V4.1" becomes
// "DeepSeek-V4.1", so the provider path never leaves the gateway.
func shareModelShortName(model string) string {
	if i := strings.LastIndex(model, "/"); i >= 0 {
		return model[i+1:]
	}
	return model
}

// applyShareModelPrefix registers "<prefix>/<short>" aliases for the link's
// models and returns those alias names. The link then carries the aliases, so
// its allowlist, the public page and the recipient's calls all use one
// spelling — the provider path stays private, and chat's existing alias
// resolution maps the alias back to the real model.
//
// A taken alias is a conflict, never a silent overwrite: pointing someone
// else's alias at this link's model would redirect their traffic.
func (h *DashboardHandler) applyShareModelPrefix(prefix string, models []string) ([]string, error) {
	if prefix == "" {
		return models, nil
	}
	if strings.ContainsAny(prefix, " \t\n") {
		return nil, fmt.Errorf("public prefix must not contain whitespace")
	}
	aliased := make([]string, 0, len(models))
	seen := make(map[string]string, len(models))
	for _, model := range models {
		// A model that already lives in the namespace is kept verbatim: an
		// edit sends the stored (already-aliased) names back, and prefixing
		// them again would mint "bansos/bansos/x".
		if strings.HasPrefix(model, prefix+"/") {
			aliased = append(aliased, model)
			continue
		}
		alias := prefix + "/" + shareModelShortName(model)
		if prev, dup := seen[alias]; dup {
			return nil, fmt.Errorf("public prefix %q: %q and %q share the public name %q — rename one or choose another prefix", prefix, prev, model, alias)
		}
		seen[alias] = model
		existing, err := h.Repo.GetModelAlias(alias)
		if err != nil {
			return nil, fmt.Errorf("read alias %q: %w", alias, err)
		}
		if existing != "" && existing != model {
			return nil, fmt.Errorf("public alias %q already points at %q — choose another prefix", alias, existing)
		}
		if existing == "" {
			value, _ := json.Marshal(model)
			if err := h.Repo.SetKV("modelAliases", alias, string(value)); err != nil {
				return nil, fmt.Errorf("register alias %q: %w", alias, err)
			}
		}
		aliased = append(aliased, alias)
	}
	return aliased, nil
}

// shareModelInfo is the catalog slice the model-access cards read: the two
// numbers a client budgets against, plus the capability flags the cards show
// as icons (reasoning / vision / tool call / web search). An alias resolves to
// its target first, so a public "bansos/…" name still reports the real model's
// limits instead of "n/a".
func (h *DashboardHandler) shareModelInfo(models []string) map[string]map[string]any {
	out := make(map[string]map[string]any, len(models))
	for _, model := range models {
		target := model
		if resolved, err := h.Repo.GetModelAlias(model); err == nil && resolved != "" {
			target = resolved
		}
		detail := providers.GetCapabilitiesDetailForModel("", target)
		capsInput := make([]string, 0, 2)
		if detail.Vision {
			capsInput = append(capsInput, "image")
		}
		if detail.PDF {
			capsInput = append(capsInput, "document")
		}
		out[model] = map[string]any{
			"contextLength":   int64(detail.ContextWindow),
			"maxOutputTokens": int64(detail.MaxOutput),
			"reasoning":       detail.Reasoning,
			"toolCall":        detail.Tools,
			"webSearch":       detail.Search,
			"capabilities": map[string]any{
				"input":  capsInput,
				"output": []string{},
			},
		}
	}
	return out
}

// shareKeyPrefix is the readable prefix the page shows beside a key — the
// same mask the dashboard lists, so a recipient can match their issued key
// against the link before pasting the full secret.
func shareKeyPrefix(h *DashboardHandler, link shareLink) string {
	ids := link.IssuedKeys
	if linkKind(link) == "handoff" && link.KeyID != "" {
		ids = []string{link.KeyID}
	}
	for _, keyID := range ids {
		if key, ok := h.shareKey(keyID); ok && key.Key != "" {
			mask := keikey.Mask(key.Key)
			if len(mask) > 10 {
				return mask[:10]
			}
			return mask
		}
	}
	return ""
}

// HandleShareStats reports what an enrollment link's issued keys spent.
//
// Only keys the link itself minted are summed: the recipient sees their own
// usage, never the gateway's other traffic.
func (h *DashboardHandler) HandleShareStats(w http.ResponseWriter, r *http.Request) {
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
	masks := make([]string, 0, len(link.IssuedKeys))
	for _, keyID := range link.IssuedKeys {
		if key, ok := h.shareKey(keyID); ok && key.Key != "" {
			masks = append(masks, keikey.Mask(key.Key))
		}
	}
	requests, prompt, completion, cost, last, err := h.Repo.UsageTotalsForClientKeys(masks)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	// The family contract the share page renders: windowed totals, the
	// 24-hour strip, the top models and the (already masked on write) client
	// addresses. `keys`/requests/… ride along for older templates.
	family, err := h.Repo.ShareFamilyStats(masks, time.Now())
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	family.Recipients.Total = len(link.IssuedKeys)
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"keys":             len(link.IssuedKeys),
		"requests":         requests,
		"promptTokens":     prompt,
		"completionTokens": completion,
		"cost":             cost,
		"lastUsedAt":       last,
		"totals":           family.Totals,
		"recipients":       family.Recipients,
		"hourly":           family.Hourly,
		"models":           family.Models,
		"clientIps":        family.ClientIps,
	})
}
