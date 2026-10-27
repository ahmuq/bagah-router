package dashboard

import (
	"net/http"
	"strconv"

	json "encoding/json/v2"

	"9router/proxy/internal/auth"
	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/log"
	"9router/proxy/internal/middleware"
)

// Audit policy: every privileged mutation the dashboard accepts writes one
// row telling WHO did it, WHAT the action was, on which target, and which
// keys changed. Never the values — a settings write records key names, a key
// rotation the new masked prefix. The trail is read-only API-wise; rows are
// written at the mutation sites and nothing deletes them (retention of the
// trail itself is a backup/restore concern, by design).
//
// The actor vocabulary is deliberately coarse. Password sessions carry no
// username (the cookie authenticates, it does not identify a person), so the
// trail reads "dashboard session" + client IP for them; SSO sessions carry
// the IdP name claim; the local CLI token is "cli". That is exactly as
// specific as the auth model allows, and more specific would be fiction.

// auditActor resolves who is behind this request, as specifically as the
// transport can honestly claim.
func auditActor(r *http.Request) string {
	if auth.ValidCLIToken(r.Header.Get(cliTokenHeader)) {
		return "cli"
	}
	// The dashboard group admits active API keys; without this branch their
	// mutations were recorded as "local (login disabled)", the opposite of
	// what happened.
	if key := middleware.GetAuthenticatedApiKey(r); key != nil {
		if key.Name != nil && *key.Name != "" {
			return "api_key:" + *key.Name
		}
		return "api_key:" + key.ID
	}
	if claims := auth.SessionClaimSet(r); claims != nil {
		if claims.Oidc {
			return actorName(claims.OidcName, claims.OidcEmail, "sso session")
		}
		if claims.Saml {
			return actorName(claims.SamlName, claims.SamlEmail, "sso session")
		}
		if claims.OidcName == "" && claims.SamlName == "" && claims.Authenticated {
			return "dashboard session"
		}
	}
	return "local (login disabled)"
}

func actorName(name, email, fallback string) string {
	if name != "" {
		return name
	}
	if email != "" {
		return email
	}
	return fallback
}

// auditDetail marshals the free-form detail; a failed marshal records the
// action without detail rather than dropping the row.
func auditDetail(detail map[string]any) string {
	if len(detail) == 0 {
		return ""
	}
	b, err := json.Marshal(detail)
	if err != nil {
		return ""
	}
	return string(b)
}

// recordAudit writes one audit row, best-effort. A full disk must not turn a
// successful mutation into a 500, and a failed write is visible in the logs.
func (h *DashboardHandler) recordAudit(r *http.Request, action, target string, detail map[string]any) {
	if h == nil || h.Repo == nil {
		return
	}
	ip := auth.LoginClientIP(r)
	if ip != "" {
		detail = withAuditIP(detail, ip)
	}
	entry := &db.AdminAuditLog{
		Actor:  auditActor(r),
		Action: action,
		Target: target,
		Detail: auditDetail(detail),
	}
	if err := h.Repo.InsertAdminAudit(entry); err != nil {
		log.Warn("audit", "insert failed", "error", err)
	}
}

// withAuditIP adds the client IP under the detail's "ip" key without
// overwriting a caller's own value.
func withAuditIP(detail map[string]any, ip string) map[string]any {
	out := make(map[string]any, len(detail)+1)
	for k, v := range detail {
		out[k] = v
	}
	if _, exists := out["ip"]; !exists {
		out["ip"] = ip
	}
	return out
}

// AuditSystemAction records a system-level action arriving at a
// package-level handler that carries no DashboardHandler (console log clears,
// level changes). Same best-effort contract as recordAudit.
func AuditSystemAction(repo *db.Repo, r *http.Request, action, target string) {
	if repo == nil || r == nil {
		return
	}
	ip := auth.LoginClientIP(r)
	detail := map[string]any{}
	if ip != "" {
		detail["ip"] = ip
	}
	entry := &db.AdminAuditLog{
		Actor:  auditActor(r),
		Action: action,
		Target: target,
		Detail: auditDetail(detail),
	}
	if err := repo.InsertAdminAudit(entry); err != nil {
		log.Warn("audit", "insert failed", "error", err)
	}
}

// HandleListAuditLogs serves the cursor-paginated audit trail read. Filters:
// limit, cursor, action, actor — the same query contract Cartethyia's console
// exposes, so the dashboard page can borrow its affordances.
func (h *DashboardHandler) HandleListAuditLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit := 50
	if v, err := strconv.Atoi(q.Get("limit")); err == nil && v > 0 {
		limit = v
	}
	page, err := h.Repo.ListAdminAuditLogs(r.Context(), limit, q.Get("cursor"), q.Get("action"), q.Get("actor"))
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	handlerutil.WriteJSON(w, http.StatusOK, page)
}
