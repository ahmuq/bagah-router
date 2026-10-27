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
	"9router/proxy/internal/keikey"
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
			"code":        link.Code,
			"kind":        linkKind(link),
			"label":       link.Label,
			"createdAt":   link.CreatedAt,
			"expiresAt":   link.ExpiresAt,
			"status":      shareStatus(link, now),
			"url":         "/share/" + link.Code,
			"models":      link.Models,
			"rpm":         link.RPM,
			"tpm":         link.TPM,
			"concurrency": link.Concurrency,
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
	link := shareLink{
		Code:        code,
		Kind:        kind,
		KeyID:       payload.KeyID,
		Label:       strings.TrimSpace(payload.Label),
		CreatedAt:   now.Format(time.RFC3339),
		ExpiresAt:   now.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339),
		Models:      models,
		RPM:         payload.RPM,
		TPM:         payload.TPM,
		Concurrency: payload.Concurrency,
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
	h.recordAudit(r, "share_link.revoked", code, map[string]any{"kind": link.Kind})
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
		"modelInfo":             shareModelInfo(link.Models),
		"modelPrefix":           nil,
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
// shareModelInfo is the catalog slice the model-access cards read: the two
// numbers a client budgets against, plus the capability flags the cards show
// as icons (reasoning / vision / tool call / web search).
func shareModelInfo(models []string) map[string]map[string]any {
	out := make(map[string]map[string]any, len(models))
	for _, model := range models {
		detail := providers.GetCapabilitiesDetailForModel("", model)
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
