package dashboard

import (
	"io"
	"net/http"

	json "encoding/json/v2"

	"9router/proxy/internal/db"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/providers"
)

// modelLimitsScope is the kv scope holding operator limit overrides. One row
// per endpoint, keyed "<provider>||<model>":
//
//	{"contextWindow":200000,"maxOutput":32000}
//
// Kept out of the customModels scope on purpose — a custom model row is a model
// the operator added, an override is a correction to one the catalog already
// knows, and deleting the row must not silently restore a wrong ceiling.
const modelLimitsScope = "modelLimits"

// modelLimitsKey joins the two halves the same way providers.ModelLimitsOverride
// reads them; both must agree or a saved override is never found again.
func modelLimitsKey(provider, model string) string {
	return provider + "||" + model
}

type modelLimitsPayload struct {
	ContextWindow int   `json:"contextWindow"`
	MaxOutput     int   `json:"maxOutput"`
	Vision        *bool `json:"vision,omitempty"`
	Search        *bool `json:"search,omitempty"`
	Reasoning     *bool `json:"reasoning,omitempty"`
	Jailbreak     *bool `json:"jailbreak,omitempty"`
	Tools         *bool `json:"tools,omitempty"`
}

// HandleSetModelLimits handles PUT /api/models/limits.
//
// The body carries the provider prefix the dashboard shows, the model id and
// the two ceilings. Sending both as 0 clears the override. Validation refuses
// an output ceiling larger than the context window — the same rule the model
// editor applies, because a number that can never be reached is a typo, not a
// preference.
func (h *DashboardHandler) HandleSetModelLimits(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	defer r.Body.Close()

	var payload struct {
		Provider string `json:"provider"`
		Model    string `json:"model"`
		modelLimitsPayload
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if payload.Provider == "" || payload.Model == "" {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "provider and model are required")
		return
	}
	if payload.ContextWindow < 0 || payload.MaxOutput < 0 {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "limits must not be negative")
		return
	}
	if payload.ContextWindow > 0 && payload.MaxOutput > payload.ContextWindow {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "max output cannot exceed the context window")
		return
	}

	// One model can be addressed three ways: the provider prefix a client
	// routes with ("bd"), the node id the dashboard stores custom rows under,
	// and the canonical alias. Save under all of them, or a correction made
	// from one surface is invisible (or unclearable) from another.
	keys := h.providerLimitKeys(payload.Provider)

	if payload.ContextWindow == 0 && payload.MaxOutput == 0 &&
		payload.Vision == nil && payload.Search == nil && payload.Reasoning == nil &&
		payload.Jailbreak == nil && payload.Tools == nil {
		for _, key := range keys {
			if err := h.Repo.DeleteKV(modelLimitsScope, modelLimitsKey(key, payload.Model)); err != nil {
				handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
				return
			}
			providers.ClearModelLimitsOverride(key, payload.Model)
		}
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "cleared": true})
		return
	}

	stored, err := json.Marshal(payload.modelLimitsPayload)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, "failed to marshal limits")
		return
	}
	for _, key := range keys {
		if err := h.Repo.SetKV(modelLimitsScope, modelLimitsKey(key, payload.Model), string(stored)); err != nil {
			handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
			return
		}
		providers.SetModelCapsOverrideFields(
			key, payload.Model,
			payload.ContextWindow, payload.MaxOutput,
			payload.Vision, payload.Search, payload.Reasoning, payload.Jailbreak, payload.Tools,
		)
	}

	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"status":        "ok",
		"provider":      payload.Provider,
		"model":         payload.Model,
		"contextWindow": payload.ContextWindow,
		"maxOutput":     payload.MaxOutput,
	})
}

// providerLimitKeys names one provider under every identity an override has to
// answer to. The prefix is what a routed model string uses, the node id is what
// the dashboard stores a compatible node's customs under, and the canonical
// alias is what a capability lookup resolves to.
func (h *DashboardHandler) providerLimitKeys(provider string) []string {
	keys := []string{provider}
	add := func(id string) {
		if id == "" {
			return
		}
		for _, existing := range keys {
			if existing == id {
				return
			}
		}
		keys = append(keys, id)
	}
	if h.Repo != nil {
		if node, _, err := h.Repo.GetProviderNodeByPrefix(provider); err == nil && node != nil {
			add(node.ID)
		}
		if node, data, err := h.Repo.GetProviderNodeByID(provider); err == nil && node != nil && data != nil {
			add(data.Prefix)
		}
	}
	add(providers.ResolveAlias(provider))
	return keys
}

// LoadModelLimits republishes the stored overrides at boot.
//
// Without this a restart would lose every correction while the rows stayed in
// the database: the caps table would answer the catalog again, and the operator
// would have to re-enter the same numbers.
func LoadModelLimits(repo *db.Repo) {
	rows, err := repo.GetKVScope(modelLimitsScope)
	if err != nil {
		return
	}
	for key, raw := range rows {
		provider, model, ok := cutModelLimitsKey(key)
		if !ok {
			continue
		}
		var payload modelLimitsPayload
		if err := json.Unmarshal([]byte(raw), &payload); err != nil {
			continue
		}
		providers.SetModelCapsOverrideFields(
			provider, model,
			payload.ContextWindow, payload.MaxOutput,
			payload.Vision, payload.Search, payload.Reasoning, payload.Jailbreak, payload.Tools,
		)
	}
}

// cutModelLimitsKey splits "<provider>||<model>". A model id may itself contain
// "|", so the split is on the first double separator rather than every "|".
func cutModelLimitsKey(key string) (provider, model string, ok bool) {
	for i := 0; i+1 < len(key); i++ {
		if key[i] == '|' && key[i+1] == '|' {
			return key[:i], key[i+2:], key[:i] != "" && key[i+2:] != ""
		}
	}
	return "", "", false
}
