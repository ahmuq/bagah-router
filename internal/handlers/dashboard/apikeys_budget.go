package dashboard

import (
	"net/http"
	"time"

	"9router/proxy/internal/budget"
	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/log"
	"9router/proxy/internal/policy"
)

// HandleGetApiKeyBudget handles GET /api/keys/{id}/budget.
//
// It answers "how much of this key's period budget is spent right now?" using
// the same resolution the request path uses — plan first, then the key's own
// columns — and the same ledger statement the limiter runs per request
// (budget.SpendFor over the resolved window). The number an operator reads here
// is therefore the number that triggers a 402, not a second estimate of it.
func (h *DashboardHandler) HandleGetApiKeyBudget(w http.ResponseWriter, r *http.Request) {
	id := getURLParam(r, "id")
	if id == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "missing apiKey id")
		return
	}
	key, err := h.Repo.GetApiKeyByID(id)
	if err != nil {
		log.Error("apikeys", "budget read: look up key failed", "error", err, "id", id)
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to read api key")
		return
	}
	if key == nil {
		handlerutil.WriteJSONError(w, http.StatusNotFound, "api key not found")
		return
	}

	pol := policy.Resolve(h.Repo, key)
	limits := budget.Limits{
		LimitMicros: pol.LimitMicros,
		LimitTokens: pol.LimitTokens,
		Period:      pol.Period,
		AlertPct:    pol.AlertPct,
		HardCutoff:  pol.HardCutoff,
	}
	now := time.Now()
	resetAt := ""
	if limits.Period != "" {
		resetAt = budget.ResolveWindow(limits.Period, now).ResetAt.UTC().Format(time.RFC3339)
	}

	// A hashed key row cannot be attributed in the ledger: the spend read
	// matches on the raw key and its masked form, and this row's key column is
	// the sentinel rather than a secret any client sends. Reporting zero spend
	// would read as "fresh key" for one that has spent its budget, so the
	// endpoint says what it cannot measure instead of inventing a number.
	if db.IsHashedKeyRow(key) {
		handlerutil.WriteJSON(w, http.StatusOK, budgetReadPayload(id, limits, budget.Spend{}, resetAt,
			"the key's secret is hashed and cannot be attributed in the usage ledger; period spend is not measured for this key"))
		return
	}

	spend := budget.Spend{}
	if limits.Armed() && key.Key != "" {
		win := budget.ResolveWindow(limits.Period, now)
		measured, err := budget.SpendFor(r.Context(), h.Repo, key.Key, win)
		if err != nil {
			// Unlike the request path, this is a read for a human: a zero here
			// would be a confident lie about a key that may be exhausted.
			log.Error("apikeys", "budget read: measure spend failed", "error", err, "id", id)
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to measure period spend")
			return
		}
		spend = measured
	}
	handlerutil.WriteJSON(w, http.StatusOK, budgetReadPayload(id, limits, spend, resetAt, ""))
}

// budgetReadPayload shapes one read into the body the dashboard renders.
// Remaining is always present (zero when an axis is unset or spent) so the UI
// does not special-case a missing field. An unarmed key reports "ok": it is
// never refused, and one status vocabulary is easier to render than two.
func budgetReadPayload(id string, limits budget.Limits, spend budget.Spend, resetAt, note string) map[string]any {
	status := budgetStatus(limits, spend)
	body := map[string]any{
		"id":              id,
		"armed":           limits.Armed(),
		"limitMicros":     limits.LimitMicros,
		"limitTokens":     limits.LimitTokens,
		"period":          limits.Period,
		"alertPct":        limits.AlertPct,
		"hardCutoff":      limits.HardCutoff,
		"spentMicros":     spend.Micros,
		"spentTokens":     spend.Tokens,
		"remainingMicros": remaining(spend.Micros, limits.LimitMicros),
		"remainingTokens": remaining(spend.Tokens, limits.LimitTokens),
		"status":          status,
	}
	if resetAt != "" {
		body["resetAt"] = resetAt
	}
	if note != "" {
		body["note"] = note
	}
	return body
}

// budgetStatus names the key's budget state with the same thresholds the
// limiter applies: a hard cutoff at the ceiling reads "exhausted" (that is the
// state that refuses requests), crossing the alert percentage reads "warning",
// everything else is "ok". A soft cutoff key that has spent its budget keeps
// serving, so it is warned about rather than reported as dead.
func budgetStatus(limits budget.Limits, spend budget.Spend) string {
	costHit := limits.LimitMicros > 0 && spend.Micros >= limits.LimitMicros
	tokenHit := limits.LimitTokens > 0 && spend.Tokens >= limits.LimitTokens
	if limits.HardCutoff && (costHit || tokenHit) {
		return "exhausted"
	}
	if costHit || tokenHit {
		return "warning"
	}
	if limits.AlertPct > 0 &&
		(percentReached(spend.Micros, limits.LimitMicros, limits.AlertPct) ||
			percentReached(spend.Tokens, limits.LimitTokens, limits.AlertPct)) {
		return "warning"
	}
	return "ok"
}

func percentReached(spent, limit int64, pct int) bool {
	if limit <= 0 || pct <= 0 {
		return false
	}
	return spent*100 >= limit*int64(pct)
}

// remaining is the headroom on one axis; zero when the axis is unset.
func remaining(spent, limit int64) int64 {
	if limit <= 0 {
		return 0
	}
	if spent >= limit {
		return 0
	}
	return limit - spent
}
