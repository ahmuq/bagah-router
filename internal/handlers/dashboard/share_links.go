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

	"9router/proxy/internal/db"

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
	shareLinksScope    = db.ShareLinksKVScope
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
	// CreatedAliases records the public aliases this link registered, so a
	// purge can undo the routing change it made. Without it, deleting a link
	// left its aliases hijacking names for good.
	CreatedAliases []string `json:"createdAliases,omitempty"`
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
		expires, err := time.Parse(time.RFC3339, link.ExpiresAt)
		if err != nil {
			// An unparseable expiry used to read as "active" and was copied
			// onto issued keys, where the auth gate also failed to parse it —
			// the key never expired. Fail closed instead.
			return shareStatusExpired
		}
		if !expires.After(now) {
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
		entryModels := link.Models
		entry := map[string]any{
			"code":         link.Code,
			"kind":         linkKind(link),
			"label":        link.Label,
			"createdAt":    link.CreatedAt,
			"expiresAt":    link.ExpiresAt,
			"status":       shareStatus(link, now),
			"url":          "/share/" + link.Code,
			"models":       entryModels,
			"rpm":          link.RPM,
			"tpm":          link.TPM,
			"concurrency":  link.Concurrency,
			"dailyLimit":   link.DailyLimit,
			"monthlyLimit": link.MonthlyLimit,
			"oneTimeLimit": link.OneTimeLimit,
			"modelPrefix":  link.ModelPrefix,
			"notes":        link.Notes,
		}
		if linkKind(link) == "handoff" && link.KeyID != "" {
			if allowed, err := h.Repo.GetAllowedModels(link.KeyID); err == nil && len(allowed) > 0 {
				entry["models"] = allowed
			} else {
				entry["models"] = []string{}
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
		keyID := strings.TrimSpace(payload.KeyID)
		key, ok := h.shareKey(keyID)
		if !ok {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "handoff links need an existing key")
			return
		}
		if key.IsActive == 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "that key is disabled")
			return
		}
		if other, found := h.otherHandoffFor(keyID, ""); found {
			handlerutil.WriteJSONError(w, http.StatusConflict,
				"that key is already revealed by handoff link "+other+" — revoke that link first")
			return
		}
	}
	if payload.RPM < 0 || payload.TPM < 0 || payload.Concurrency < 0 ||
		payload.DailyLimit < 0 || payload.MonthlyLimit < 0 || payload.OneTimeLimit < 0 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "limits must not be negative")
		return
	}
	models := make([]string, 0, len(payload.Models))
	seenModel := make(map[string]bool, len(payload.Models))
	for _, m := range payload.Models {
		trimmed := strings.TrimSpace(m)
		if trimmed == "" || seenModel[trimmed] {
			continue
		}
		seenModel[trimmed] = true
		models = append(models, trimmed)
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
	var createdAliases []string
	if prefix != "" {
		aliased, created, err := h.applyShareModelPrefix(prefix, models)
		if err != nil {
			handlerutil.WriteJSONError(w, http.StatusConflict, err.Error())
			return
		}
		models = aliased
		createdAliases = created
	}
	// Handoff reveals an existing key, and "allowed models" on this form means
	// what the recipient may call: apply it to the key itself. Leaving it out
	// promised a restriction that never existed — the key kept its
	// unrestricted allowlist.
	if kind == "handoff" && len(models) > 0 {
		keyID := strings.TrimSpace(payload.KeyID)
		if err := h.Repo.SetAllowedModels(keyID, models); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		keikey.DefaultAuthCache().InvalidateByID(keyID)
	}
	link := shareLink{
		Code:           code,
		Kind:           kind,
		KeyID:          strings.TrimSpace(payload.KeyID),
		Label:          strings.TrimSpace(payload.Label),
		CreatedAt:      now.Format(time.RFC3339),
		ExpiresAt:      now.Add(time.Duration(hours) * time.Hour).Format(time.RFC3339),
		Models:         models,
		RPM:            payload.RPM,
		TPM:            payload.TPM,
		Concurrency:    payload.Concurrency,
		DailyLimit:     payload.DailyLimit,
		MonthlyLimit:   payload.MonthlyLimit,
		OneTimeLimit:   payload.OneTimeLimit,
		Notes:          payload.Notes,
		ModelPrefix:    prefix,
		CreatedAliases: createdAliases,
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
	// Stamp after the link exists: a failure here must not leave the operator's
	// key barred from the dashboard with no link to release it.
	if kind == "handoff" {
		keyID := strings.TrimSpace(payload.KeyID)
		if err := h.Repo.SetApiKeyShareLinkCode(keyID, code); err != nil {
			_ = h.Repo.DeleteKV(shareLinksScope, code)
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		keikey.DefaultAuthCache().InvalidateByID(keyID)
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
	// Family first: if deactivation fails the link is still active, so the
	// operator sees a failed revoke instead of a revoked link with live keys.
	revokedIDs, deactivateErr := h.Repo.DeactivateShareKeys(r.Context(), code)
	if deactivateErr != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, deactivateErr.Error())
		return
	}
	for _, id := range revokedIDs {
		keikey.DefaultAuthCache().InvalidateByID(id)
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
	h.recordAudit(r, "share_link.revoked", code, map[string]any{
		"kind":        link.Kind,
		"revokedKeys": len(revokedIDs),
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":      "ok",
		"revoked":     true,
		"revokedKeys": len(revokedIDs),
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

	// Presence-aware on purpose: an omitted field means "leave it alone".
	// Value-typed fields made {"label":"x"} decode Models as nil, compare it as
	// a change, wipe the link's models and then clear every issued key's
	// allowlist — a partial edit silently widened each recipient to all
	// models.
	var payload struct {
		Label          *string     `json:"label"`
		ExpiresInHours *int        `json:"expiresInHours"`
		Models         *[]string   `json:"models"`
		RPM            *int        `json:"rpm"`
		TPM            *int        `json:"tpm"`
		Concurrency    *int        `json:"concurrency"`
		DailyLimit     *int        `json:"dailyLimit"`
		MonthlyLimit   *int        `json:"monthlyLimit"`
		OneTimeLimit   *int        `json:"oneTimeLimit"`
		Notes          *shareNotes `json:"notes"`
		ModelPrefix    *string     `json:"modelPrefix"`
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

	// Validate every present limit before touching anything.
	for _, field := range []struct {
		name  string
		value *int
	}{
		{"rpm", payload.RPM}, {"tpm", payload.TPM}, {"concurrency", payload.Concurrency},
		{"dailyLimit", payload.DailyLimit}, {"monthlyLimit", payload.MonthlyLimit}, {"oneTimeLimit", payload.OneTimeLimit},
	} {
		if field.value != nil && *field.value < 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, field.name+" must not be negative")
			return
		}
	}

	changed := make([]string, 0, 8)
	var createdAliases []string

	if payload.Models != nil {
		models := make([]string, 0, len(*payload.Models))
		seen := make(map[string]bool, len(*payload.Models))
		for _, m := range *payload.Models {
			m = strings.TrimSpace(m)
			if m == "" || seen[m] {
				continue
			}
			seen[m] = true
			models = append(models, m)
		}
		if payload.ModelPrefix != nil {
			link.ModelPrefix = normalizeShareModelPrefix(*payload.ModelPrefix)
		}
		if link.ModelPrefix != "" {
			aliased, created, err := h.applyShareModelPrefix(link.ModelPrefix, models)
			if err != nil {
				handlerutil.WriteJSONError(w, http.StatusConflict, err.Error())
				return
			}
			models = aliased
			createdAliases = created
		}
		if !equalStringSlices(link.Models, models) {
			link.Models = models
			changed = append(changed, "models")
		}
	}

	if payload.ModelPrefix != nil && !strings.Contains(strings.Join(changed, ","), "models") {
		prefix := normalizeShareModelPrefix(*payload.ModelPrefix)
		if link.ModelPrefix != prefix {
			link.ModelPrefix = prefix
			changed = append(changed, "modelPrefix")
		}
	}
	if payload.Label != nil && link.Label != strings.TrimSpace(*payload.Label) {
		link.Label = strings.TrimSpace(*payload.Label)
		changed = append(changed, "label")
	}
	// Expiry: 0 (or absent) keeps the current window; a real value is clamped
	// exactly like create, because an unbounded duration overflows into the
	// past and a multi-year link outlives what the operator offered.
	if payload.ExpiresInHours != nil && *payload.ExpiresInHours != 0 {
		hours := *payload.ExpiresInHours
		if hours < 0 {
			handlerutil.WriteJSONError(w, http.StatusBadRequest, "expiresInHours must be positive")
			return
		}
		if hours > shareMaxHours {
			hours = shareMaxHours
		}
		link.ExpiresAt = time.Now().UTC().Add(time.Duration(hours) * time.Hour).Format(time.RFC3339)
		changed = append(changed, "expiresAt")
	}
	if len(createdAliases) > 0 {
		known := make(map[string]bool, len(link.CreatedAliases))
		for _, a := range link.CreatedAliases {
			known[a] = true
		}
		for _, a := range createdAliases {
			if !known[a] {
				link.CreatedAliases = append(link.CreatedAliases, a)
			}
		}
	}
	if payload.RPM != nil || payload.TPM != nil || payload.Concurrency != nil {
		if payload.RPM != nil {
			link.RPM = *payload.RPM
		}
		if payload.TPM != nil {
			link.TPM = *payload.TPM
		}
		if payload.Concurrency != nil {
			link.Concurrency = *payload.Concurrency
		}
		changed = append(changed, "rateLimits")
	}
	if payload.DailyLimit != nil || payload.MonthlyLimit != nil || payload.OneTimeLimit != nil {
		if payload.DailyLimit != nil {
			link.DailyLimit = *payload.DailyLimit
		}
		if payload.MonthlyLimit != nil {
			link.MonthlyLimit = *payload.MonthlyLimit
		}
		if payload.OneTimeLimit != nil {
			link.OneTimeLimit = *payload.OneTimeLimit
		}
		changed = append(changed, "tokenLimits")
	}
	if payload.Notes != nil && link.Notes != *payload.Notes {
		link.Notes = *payload.Notes
		changed = append(changed, "notes")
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

	if linkKind(link) == "handoff" && link.KeyID != "" {
		// Keep the family link current for links created before stamping
		// existed, and for any client that edits through an older path.
		if err := h.Repo.SetApiKeyShareLinkCode(link.KeyID, code); err != nil {
			log.Warn("share", "handoff key stamp failed", "key", link.KeyID, "error", err)
		}
		keikey.DefaultAuthCache().InvalidateByID(link.KeyID)
	}
	// A handoff link edits the revealed key's allowlist when the form supplies
	// one — same promise as create. An empty list keeps the key's own policy.
	if linkKind(link) == "handoff" && payload.Models != nil && len(link.Models) > 0 && link.KeyID != "" {
		if err := h.Repo.SetAllowedModels(link.KeyID, link.Models); err != nil {
			log.Warn("share", "handoff allowlist update failed", "key", link.KeyID, "error", err)
		}
		keikey.DefaultAuthCache().InvalidateByID(link.KeyID)
	}
	// Propagate the edit to every issued key. The page advertises the link's
	// policy the moment it is saved; leaving existing recipients on the old
	// limits would mean an operator tightening a link after abuse did not
	// tighten anyone who already held a key.
	changedSet := strings.Join(changed, ",")
	for _, keyID := range link.IssuedKeys {
		if strings.Contains(changedSet, "models") {
			if err := h.Repo.SetAllowedModels(keyID, link.Models); err != nil {
				log.Warn("share", "sync issued key allowlist failed", "key", keyID, "error", err)
			}
		}
		if strings.Contains(changedSet, "rateLimits") {
			if err := h.Repo.SetApiKeyRateLimit(keyID, link.RPM, link.TPM, link.Concurrency); err != nil {
				log.Warn("share", "sync issued key rate limits failed", "key", keyID, "error", err)
			}
		}
		if strings.Contains(changedSet, "tokenLimits") {
			if err := h.Repo.SetApiKeyWindowQuotas(keyID, link.DailyLimit, link.MonthlyLimit); err != nil {
				log.Warn("share", "sync issued key window quotas failed", "key", keyID, "error", err)
			}
			if err := h.Repo.SetApiKeyBudget(keyID, link.OneTimeLimit, 0); err != nil {
				log.Warn("share", "sync issued key lifetime budget failed", "key", keyID, "error", err)
			}
		}
		if strings.Contains(changedSet, "expiresAt") && link.ExpiresAt != "" {
			if err := h.Repo.SetApiKeyExpiry(keyID, link.ExpiresAt); err != nil {
				log.Warn("share", "sync issued key expiry failed", "key", keyID, "error", err)
			}
		}
		keikey.DefaultAuthCache().InvalidateByID(keyID)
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
	h.removeLinkAliases(link)
	// The link is gone, so a remaining stamp would bar the key from the
	// dashboard with nothing left to revoke. Release it unless another handoff
	// still reveals the same key.
	if linkKind(link) == "handoff" && link.KeyID != "" {
		if _, stillShared := h.otherHandoffFor(link.KeyID, code); !stillShared {
			if err := h.Repo.SetApiKeyShareLinkCode(link.KeyID, ""); err != nil {
				log.Warn("share", "handoff key un-stamp failed", "key", link.KeyID, "error", err)
			}
			keikey.DefaultAuthCache().InvalidateByID(link.KeyID)
		}
	}
	h.recordAudit(r, "share_link.purged", code, map[string]any{
		"kind":       linkKind(link),
		"label":      link.Label,
		"issuedKeys": len(link.IssuedKeys),
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "deleted": true})
}

// removeLinkAliases undoes the routing a purged link created: each alias it
// registered is deleted when no other stored link still lists it and its
// target is one of the link's own models. Deleting an alias that another link
// depends on would break that link's page and requests.
func (h *DashboardHandler) removeLinkAliases(link shareLink) {
	if len(link.CreatedAliases) == 0 {
		return
	}
	stillUsed := make(map[string]bool)
	if rows, err := h.Repo.GetKVScope(shareLinksScope); err == nil {
		for _, raw := range rows {
			var other shareLink
			if json.Unmarshal([]byte(raw), &other) != nil {
				continue
			}
			for _, alias := range other.Models {
				stillUsed[alias] = true
			}
		}
	}
	ownTargets := make(map[string]bool, len(link.Models))
	for _, m := range link.Models {
		ownTargets[m] = true
	}
	aliases, err := h.Repo.GetKVScope("modelAliases")
	if err != nil {
		return
	}
	for _, alias := range link.CreatedAliases {
		if stillUsed[alias] {
			continue
		}
		raw, ok := aliases[alias]
		if !ok {
			continue
		}
		var target string
		if json.Unmarshal([]byte(raw), &target) != nil || !ownTargets[target] {
			continue
		}
		if err := h.Repo.DeleteKV("modelAliases", alias); err != nil {
			log.Warn("share", "alias cleanup failed", "alias", alias, "error", err)
		}
	}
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
	// Links created before handoff keys were stamped: mark the revealed key the
	// first time the page is opened, so the dashboard gate and family revoke
	// cover it without requiring the operator to edit the link.
	if linkKind(link) == "handoff" && link.KeyID != "" {
		if err := h.Repo.SetApiKeyShareLinkCode(link.KeyID, code); err != nil {
			log.Warn("share", "handoff lazy stamp failed", "key", link.KeyID, "error", err)
		} else {
			keikey.DefaultAuthCache().InvalidateByID(link.KeyID)
		}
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
			// A handoff reveals an existing key: what it may do is the key's
			// own policy, not the link's. Rendering the link's limits/models
			// told recipients "unlimited" about a key that was capped.
			payload["requestsPerMinute"] = intOrZero(key.RateLimitRPM)
			payload["rpm"] = intOrZero(key.RateLimitRPM)
			payload["tpm"] = intOrZero(key.RateLimitTPM)
			payload["maxConcurrentRequests"] = intOrZero(key.RateLimitConcurrency)
			payload["concurrency"] = intOrZero(key.RateLimitConcurrency)
			payload["dailyLimit"] = intOrZero(key.DailyQuota)
			payload["monthlyLimit"] = intOrZero(key.MonthlyQuota)
			payload["oneTimeLimit"] = intOrZero(key.TokenQuota)
			if allowed, err := h.Repo.GetAllowedModels(key.ID); err == nil && len(allowed) > 0 {
				payload["models"] = allowed
				payload["modelInfo"] = h.shareModelInfo(allowed)
			} else {
				payload["models"] = []string{}
				payload["modelInfo"] = h.shareModelInfo(nil)
			}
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

	// A public endpoint reads a bounded body: the hint is a few bytes and an
	// unbounded read is a free memory amplifier on the box this serves.
	body, _ := io.ReadAll(io.LimitReader(r.Body, 4096))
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
		// Truncate on a rune boundary: a split multibyte rune is invalid UTF-8,
		// and the response marshal then failed after the key already existed.
		runes := []rune(name)
		if len(runes) > 64 {
			runes = runes[:64]
		}
		name = string(runes)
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
	// Any later failure leaves a key whose secret was never delivered; delete
	// it instead of leaving an active orphan the dashboard lists (and, if the
	// allowlist write failed, one that is unrestricted).
	failIssue := func(msg string) {
		_ = h.Repo.DeleteApiKey(keyID)
		keikey.DefaultAuthCache().InvalidateByID(keyID)
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, msg)
	}
	if err := h.Repo.SetApiKeyDisplay(keyID, keikey.Mask(secret)); err != nil {
		failIssue(err.Error())
		return
	}
	// Provenance mirrors the reference's issued-child columns: which link, the
	// parent key when the link has one, and the claiming address.
	if err := h.Repo.SetApiKeyShareProvenance(keyID, link.KeyID, code, clientIP, clientIPKey); err != nil {
		failIssue(err.Error())
		return
	}
	if link.RPM > 0 || link.TPM > 0 || link.Concurrency > 0 {
		if err := h.Repo.SetApiKeyRateLimit(keyID, link.RPM, link.TPM, link.Concurrency); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
	}
	if link.ExpiresAt != "" {
		if err := h.Repo.SetApiKeyExpiry(keyID, link.ExpiresAt); err != nil {
			// The key exists but will not expire; the secret was never sent.
			// Delete it rather than announce an expiry that is not real.
			failIssue("failed to apply the link expiry")
			return
		}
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
// shareGrantedModels reports the model list a link's public page advertises.
// For an enrollment link that is the link's own policy; for a handoff it is the
// revealed key's allowlist, because the key's policy is what the page renders
// and what the request path enforces. The stats read must scope by the same
// list the page shows, or a public breakdown names models the link never
// granted.
func (h *DashboardHandler) shareGrantedModels(link shareLink) []string {
	if linkKind(link) != "handoff" {
		return link.Models
	}
	key, ok := h.shareKey(link.KeyID)
	if !ok {
		return nil
	}
	allowed, err := h.Repo.GetAllowedModels(key.ID)
	if err != nil {
		return nil
	}
	return allowed
}

// resolveShareModelTarget follows the alias chain to the model a ledger row
// would have been recorded as. Bounded like every other chain walk in this
// file: an alias that cycles back on itself terminates instead of hanging.
func (h *DashboardHandler) resolveShareModelTarget(model string) string {
	target := model
	for hop := 0; hop < 8; hop++ {
		resolved, err := h.Repo.GetModelAlias(target)
		if err != nil || resolved == "" || resolved == target {
			break
		}
		target = resolved
	}
	return target
}

// publicizeShareModels maps ledger model ids onto the public names a prefixed
// link advertises and merges rows that collapse to the same public name.
//
// Only the link's own models are published. The ledger's model column carries
// whatever the upstream actually served, which is not the same thing: a relay
// behind an alias can answer from a combo, several spellings name the same
// model, and a handed-off key may also be used by its owner. Renaming any of
// those into the link's namespace is precisely the leak the prefix exists to
// prevent — a share page promised two models printed eight, exposing the
// combo's members by name.
//
// A row is published only when it resolves to one of the link's models: the
// alias itself, its target after any number of hops, or (for a link whose
// model is a combo) one of that combo's members, which fold into the combo's
// single public name. Anything else is dropped rather than renamed.
func (h *DashboardHandler) publicizeShareModels(prefix string, promised []string, models []db.ShareFamilyModelRow) []db.ShareFamilyModelRow {
	if len(promised) == 0 {
		return models
	}
	// target -> the public name it is published under, and the patterns the
	// link allows verbatim (a pattern is a permission, never a name).
	owners := make(map[string]string, len(promised)*2)
	patterns := make([]string, 0, len(promised))
	claim := func(target, public string) {
		if target == "" {
			return
		}
		owners[target] = public
		resolved := target
		for hop := 0; hop < 8; hop++ {
			next, err := h.Repo.GetModelAlias(resolved)
			if err != nil || next == "" || next == resolved {
				break
			}
			resolved = next
			owners[resolved] = public
		}
		// The ledger records the model the upstream answered with, and an
		// OpenAI-shaped provider reports the bare id ("deepseek-chat") rather
		// than the gateway's "provider/model" path. Claim that spelling too, or
		// a correctly-routed request is dropped from the page it was granted.
		// A short name only ever claimed once: two granted models can share
		// one, and folding both into whichever was listed last would bill the
		// wrong row.
		if short := shareModelShortName(resolved); short != resolved {
			if _, taken := owners[short]; !taken {
				owners[short] = public
			}
		}
	}
	for _, p := range promised {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.Contains(p, "*") {
			patterns = append(patterns, p)
			continue
		}
		public := p
		if prefix != "" && !strings.HasPrefix(p, prefix+"/") {
			public = prefix + "/" + shareModelShortName(p)
		}
		claim(p, public)
		// A link may be granted a combo by name. The ledger records the member
		// the combo picked, never the combo, so the members are claimed too —
		// otherwise a working combo link would publish an empty breakdown.
		if combo, err := h.Repo.GetComboByName(h.resolveShareModelTarget(p)); err == nil && combo != nil {
			for _, member := range combo.ModelNames() {
				claim(member, public)
			}
		}
	}

	merged := make(map[string]db.ShareFamilyModelRow, len(promised))
	for _, row := range models {
		target := h.resolveShareModelTarget(row.ModelID)
		public, ok := owners[row.ModelID]
		if !ok {
			public, ok = owners[target]
		}
		if !ok {
			// A patterned grant publishes the ledger's own id: there is no
			// single name to fold it onto, and inventing one would be a lie
			// about which model served the turn.
			// The pattern is written in the link's public namespace
			// ("bansos/claude-*"), so it is matched against the public
			// spelling of the served model; the ledger's own id is matched
			// too, for a link granted a bare pattern without a prefix.
			publicName := shareModelShortName(target)
			if prefix != "" {
				publicName = prefix + "/" + publicName
			}
			for _, pattern := range patterns {
				if providers.MatchAllowPattern(pattern, publicName) ||
					providers.MatchAllowPattern(pattern, row.ModelID) ||
					providers.MatchAllowPattern(pattern, target) {
					public = row.ModelID
					ok = true
					break
				}
			}
		}
		if !ok {
			continue
		}
		acc := merged[public]
		acc.ModelID = public
		acc.Requests += row.Requests
		acc.Tokens += row.Tokens
		merged[public] = acc
	}
	out := make([]db.ShareFamilyModelRow, 0, len(merged))
	for _, row := range merged {
		out = append(out, row)
	}
	return out
}

// otherHandoffFor reports a stored handoff link (other than excludeCode) that
// reveals keyID. A key holds one shareLinkCode, so two live handoffs of the
// same key would fight over the stamp: editing or revoking one would break the
// other.
func (h *DashboardHandler) otherHandoffFor(keyID, excludeCode string) (string, bool) {
	rows, err := h.Repo.GetKVScope(shareLinksScope)
	if err != nil {
		return "", false
	}
	for code, raw := range rows {
		if code == excludeCode {
			continue
		}
		var link shareLink
		if json.Unmarshal([]byte(raw), &link) != nil {
			continue
		}
		if linkKind(link) == "handoff" && link.KeyID == keyID {
			return code, true
		}
	}
	return "", false
}

// linkIDs is the key family a link speaks for: every minted key, or the handoff
// key it reveals. A handoff page that reported zero recipients and zero traffic
// looked broken while its key was busy.
func linkIDs(link shareLink) []string {
	if linkKind(link) == "handoff" {
		if link.KeyID == "" {
			return nil
		}
		return []string{link.KeyID}
	}
	return link.IssuedKeys
}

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
func (h *DashboardHandler) applyShareModelPrefix(prefix string, models []string) ([]string, []string, error) {
	if prefix == "" {
		return models, nil, nil
	}
	if strings.ContainsAny(prefix, " \t\n") {
		return nil, nil, fmt.Errorf("public prefix must not contain whitespace")
	}
	// A prefix that shadows a real provider id or node prefix turns every
	// request for ag/<model>, openai/<model>, … into this link's alias — the
	// cross-provider hijack the repo forbids. The namespace must be one the
	// gateway does not already route on.
	_, isKnownProvider := providers.KnownProviders[prefix]
	isKnownAlias := false
	for id := range providers.KnownProviders {
		if providers.GetProviderAlias(id) == prefix {
			isKnownAlias = true
			break
		}
	}
	if isKnownProvider || isKnownAlias {
		return nil, nil, fmt.Errorf("public prefix %q collides with a provider id or alias — choose a namespace of your own", prefix)
	}
	if h.Repo != nil {
		if node, _, err := h.Repo.GetProviderNodeByPrefix(prefix); err == nil && node != nil {
			return nil, nil, fmt.Errorf("public prefix %q collides with provider node %q", prefix, node.ID)
		}
	}
	aliased := make([]string, 0, len(models))
	created := make([]string, 0, len(models))
	seen := make(map[string]string, len(models))
	for _, model := range models {
		// A pattern is a permission, not a name: "deepseek-*" cannot be
		// aliased (nothing would ever request the literal star), so it stays
		// verbatim in the allowlist and the public page shows the pattern.
		if strings.Contains(model, "*") {
			aliased = append(aliased, model)
			continue
		}
		// A model that already lives in the namespace is kept verbatim: an
		// edit sends the stored (already-aliased) names back, and prefixing
		// them again would mint "bansos/bansos/x".
		if strings.HasPrefix(model, prefix+"/") {
			aliased = append(aliased, model)
			created = append(created, model)
			continue
		}
		alias := prefix + "/" + shareModelShortName(model)
		if prev, dup := seen[alias]; dup {
			return nil, nil, fmt.Errorf("public prefix %q: %q and %q share the public name %q — rename one or choose another prefix", prefix, prev, model, alias)
		}
		seen[alias] = model
		existing, err := h.Repo.GetModelAlias(alias)
		if err != nil {
			return nil, nil, fmt.Errorf("read alias %q: %w", alias, err)
		}
		if existing != "" && existing != model {
			return nil, nil, fmt.Errorf("public alias %q already points at %q — choose another prefix", alias, existing)
		}
		if existing == "" {
			value, _ := json.Marshal(model)
			if err := h.Repo.SetKV("modelAliases", alias, string(value)); err != nil {
				return nil, nil, fmt.Errorf("register alias %q: %w", alias, err)
			}
		}
		aliased = append(aliased, alias)
		created = append(created, alias)
	}
	return aliased, created, nil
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
		// Follow the chain, not one hop: an edited prefix could leave an
		// alias pointing at another alias, and the cards then lost their
		// context/out numbers.
		for hop := 0; hop < 8; hop++ {
			resolved, err := h.Repo.GetModelAlias(target)
			if err != nil || resolved == "" || resolved == target {
				break
			}
			target = resolved
		}
		// The provider segment is what the capability chain keys every
		// operator declaration on: custom-model rows, provider token limits
		// and the dashboard's model-limits overrides all require it. Passing
		// "" fell through to the catalog, so a hand-declared 384k output
		// rendered as the catalog's 124k on the share page.
		provider := ""
		if i := strings.Index(target, "/"); i > 0 {
			provider = target[:i]
		}
		detail := providers.GetCapabilitiesDetailForModel(provider, target)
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
	// The ledger writes clientKey with handlerutil.MaskAPIKey (see the chat
	// usage writer); matching it with keikey's display mask never matched a
	// row, so every share stat read zero.
	keyIDs := link.IssuedKeys
	if linkKind(link) == "handoff" && link.KeyID != "" {
		keyIDs = []string{link.KeyID}
	}
	masks := make([]string, 0, len(keyIDs))
	for _, keyID := range keyIDs {
		if key, ok := h.shareKey(keyID); ok && key.Key != "" {
			masks = append(masks, handlerutil.MaskAPIKey(key.Key))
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
	family.Recipients.Total = len(linkIDs(link))
	// Public model names: the ledger records the real model, but the share page
	// promised "<prefix>/<short>" — showing the provider path there leaks
	// exactly what the prefix exists to hide.
	// Only the models this link grants belong on its public page. A handoff key
	// is also the owner's own key, so the ledger behind it carries their other
	// traffic, and a combo answers under its members' names — neither is part of
	// what the recipient was promised.
	family.Models = h.publicizeShareModels(link.ModelPrefix, h.shareGrantedModels(link), family.Models)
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
