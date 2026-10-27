package dashboard

import (
	"io"
	"net/http"

	json "encoding/json/v2"

	"9router/proxy/internal/handlerutil"
)

// HandleGetGatewaySwitch reports the global invoke switch.
func (h *DashboardHandler) HandleGetGatewaySwitch(w http.ResponseWriter, r *http.Request) {
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"paused": h.Repo.GetGatewayPaused()})
}

// HandleSetGatewaySwitch toggles it. Pausing refuses every /v1 request with
// 503 without deleting a key, disabling a connection or touching a combo: the
// state is one flag, and flipping it back resumes exactly what was running.
func (h *DashboardHandler) HandleSetGatewaySwitch(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "failed to read body")
		return
	}
	defer r.Body.Close()
	var payload struct {
		Paused bool `json:"paused"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		handlerutil.WriteJSONError(w, http.StatusBadRequest, "invalid JSON")
		return
	}
	if err := h.Repo.SetGatewayPaused(payload.Paused); err != nil {
		handlerutil.WriteJSONError(w, http.StatusInternalServerError, err.Error())
		return
	}
	h.recordAudit(r, "settings.gateway_switch.updated", "gateway", map[string]any{"paused": payload.Paused})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"status": "ok", "paused": payload.Paused})
}
