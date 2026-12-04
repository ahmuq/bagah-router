package dashboard

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"io"
	"net/http"
	"runtime"
	"strings"

	"9router/proxy/internal/config"
	"9router/proxy/internal/handlerutil"
	"9router/proxy/internal/log"
	"9router/proxy/internal/tunnel"
)

// The tunnel package owns cloudflared, the Cloudflare API, the state file and
// every Tailscale probe. This file is the HTTP adapter: it reads the settings
// row, calls one package entry point, and maps the outcome onto the JSON shape
// the dashboard already consumes. Nothing here shells out to a binary or
// inspects a process, so a behaviour change in the tunnel lifecycle has exactly
// one place to land.
//
// The three Tailscale entry points are seams because a handler test must not
// touch the developer's daemon: `enable` runs `tailscale up`, and `enable`
// without a key can reset a working funnel. A fake is installed by the handler
// tests; the live values are the package functions.
var (
	tailscaleCheckFn   = tunnel.CheckTailscale
	tailscaleEnableFn  = tunnel.EnableTailscale
	tailscaleDisableFn = tunnel.DisableTailscale
)

// HandleTunnelStatus handles GET /api/tunnel/status.
// Returns current state of Cloudflare Tunnel and Tailscale Funnel.
func (h *DashboardHandler) HandleTunnelStatus(w http.ResponseWriter, r *http.Request) {
	raw, err := h.Repo.GetSettingsRaw()
	if err != nil || raw == nil {
		raw = map[string]any{}
	}

	tunnelEnabled, _ := raw["tunnelEnabled"].(bool)
	// Fallback only. The tunnel state file is the authority for the live
	// hostname and tunnel.Status prefers it; this value is read solely so a
	// gateway restored from a database backup — settings intact, no state file —
	// still has an address to show.
	tunnelURL, _ := raw["tunnelUrl"].(string)
	tunnelCustomDomain, _ := raw["tunnelCustomDomain"].(string)

	tailscaleEnabled, _ := raw["tailscaleEnabled"].(bool)
	tailscaleURL, _ := raw["tailscaleUrl"].(string)
	ts := tailscaleCheckFn(r.Context())
	if ts.TunnelURL != "" && tailscaleURL == "" {
		tailscaleURL = ts.TunnelURL
	}
	tailscaleRunning := ts.LoggedIn
	if !ts.Installed && tailscaleEnabled && tailscaleURL != "" {
		// A gateway whose Tailscale lives on another host cannot probe it; the
		// settings row is all it has, and reporting "stopped" there would hide
		// a funnel the operator is using.
		tailscaleRunning = true
	}

	// The Cloudflare status comes from the tunnel package, which probes the
	// recorded PID rather than trusting the stored URL: a settings flag with
	// no live process is a dead tunnel, and the dashboard must show that.
	status := tunnel.Status(tunnelEnabled, tunnelURL, tunnelCustomDomain)

	// The stored credentials are returned so the form can be repopulated. They
	// travel over the authenticated dashboard session, and without them a
	// restore leaves blank token fields beside a connected tunnel.
	tunnelToken, _ := raw["tunnelToken"].(string)
	cfAPIToken, _ := raw["tunnelCfApiToken"].(string)
	tailscaleKey, _ := raw["tailscaleAuthKey"].(string)

	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"tunnel": map[string]any{
			"enabled":         status.Enabled,
			"settingsEnabled": status.SettingsEnabled,
			"tunnelUrl":       status.TunnelURL,
			"shortId":         status.ShortID,
			"publicUrl":       status.PublicURL,
			"running":         status.Running,
			"mode":            status.Mode,
			"customDomain":    status.CustomDomain,
			"workerUrl":       tunnel.WorkerURL(),
			"previousUrl":     status.PreviousURL,
			"rotatedAt":       status.RotatedAt,
			"state":           status.State,
			"reconnecting":    tunnel.IsReconnecting(),
			"token":           tunnelToken,
			"cfApiToken":      cfAPIToken,
		},
		"tailscale": map[string]any{
			"enabled":         tailscaleEnabled,
			"settingsEnabled": tailscaleEnabled,
			"tunnelUrl":       tailscaleURL,
			"running":         tailscaleRunning && tailscaleEnabled,
			"loggedIn":        ts.LoggedIn,
			"authKey":         tailscaleKey,
		},
		"download": map[string]any{
			"downloading": false,
			"progress":    0,
		},
	})
}

// tunnelEnableRequest is the optional body of POST /api/tunnel/enable. Every
// field is optional so a caller that posts nothing still gets a quick tunnel.
type tunnelEnableRequest struct {
	ShortID      string `json:"shortId"`
	Token        string `json:"token"`
	CustomDomain string `json:"customDomain"`
	Protocol     string `json:"protocol"`
	// CFAPIToken switches the enable into auto-provisioning: the tunnel, its
	// ingress rule and its DNS record are created from this token, so no
	// manual Cloudflare dashboard step is left.
	CFAPIToken string `json:"cfApiToken"`
	// CFAccountID is optional; when empty the first account the token reaches
	// is used.
	CFAccountID string `json:"cfAccountId"`
	// CFZone is the domain hosting the hostname, e.g. "example.com".
	CFZone string `json:"cfZone"`
}

// HandleTunnelEnable handles POST /api/tunnel/enable.
//
// Mirrors upstream enableTunnel: reuse a healthy tunnel, otherwise download
// cloudflared if needed, spawn it, register the shortId, and wait until the
// public URL answers before reporting success.
func (h *DashboardHandler) HandleTunnelEnable(w http.ResponseWriter, r *http.Request) {
	var req tunnelEnableRequest
	// An empty body is valid — it means "quick tunnel, generated id".
	if r.Body != nil {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 64<<10))
		_ = json.Unmarshal(body, &req)
	}

	// The tunnel publishes the gateway to the internet, so it must not start
	// while the dashboard still accepts unauthenticated requests. This is the
	// same gate the frontend applies, enforced here so a direct API call cannot
	// bypass it.
	raw, err := h.Repo.GetSettingsRaw()
	if err != nil || raw == nil {
		raw = map[string]any{}
	}
	if gateErr := tunnelSafetyGate(raw); gateErr != nil {
		writePlainError(w, http.StatusBadRequest, gateErr.Error())
		return
	}

	// The mapping service is read here rather than inside the tunnel package
	// because the settings row is this handler's. Applying it before Enable
	// means a rotation mid-tunnel registers with the same service the initial
	// enable used.
	if v, ok := raw["tunnelWorkerUrl"].(string); ok {
		tunnel.SetWorkerURL(v)
	}

	// Both credentials are persisted so a restored configuration works without
	// being set up again. The tunnel token is what `cloudflared tunnel run`
	// authenticates with, and the API token is what Auto Setup provisions with;
	// without storing them a restart of a named tunnel asks for them again.
	persist := map[string]any{}
	if strings.TrimSpace(req.Token) != "" {
		persist["tunnelToken"] = req.Token
	}
	if strings.TrimSpace(req.CFAPIToken) != "" {
		persist["tunnelCfApiToken"] = req.CFAPIToken
	}
	// The account and zone are not needed to enable — provisioning resolves
	// both — but repair-origin does need them, and it runs in a later request
	// with nothing else to reconstruct from.
	if strings.TrimSpace(req.CFAccountID) != "" {
		persist["tunnelCfAccountId"] = req.CFAccountID
	}
	if strings.TrimSpace(req.CFZone) != "" {
		persist["tunnelCfZone"] = req.CFZone
	}
	if len(persist) > 0 {
		if err := h.Repo.UpdateSettingsRaw(persist); err != nil {
			log.Warn("tunnel", "could not persist tunnel credentials; a restore will need them re-entered", "error", err)
		}
	}

	// Detached from the request on purpose. Enable spawns cloudflared and then
	// waits out its own budgets (90s for the quick-tunnel URL, 60s for the
	// health probe); running that on r.Context() meant a browser that gave up
	// waiting, or a navigated-away tab, cancelled the start mid-flight — the
	// log showed `WaitForHealth: context canceled` with a live connector it
	// then abandoned. The operator's cancel is /api/tunnel/disable, which sets
	// the token Enable polls, not a dropped HTTP connection.
	res, err := tunnel.Enable(context.WithoutCancel(r.Context()), tunnel.Options{
		CustomShortID: req.ShortID,
		Token:         req.Token,
		CustomDomain:  req.CustomDomain,
		Protocol:      req.Protocol,
		Cloudflare: tunnel.CloudflareOptions{
			APIToken:  req.CFAPIToken,
			AccountID: req.CFAccountID,
			Zone:      req.CFZone,
			Hostname:  req.CustomDomain,
		},
	})
	if err != nil {
		// A start already in flight is not a failure: a quick tunnel waits up
		// to 90 seconds for its URL, and a second click during that window is
		// a retry hint. 409 lets the dashboard say "starting" instead of
		// painting a 500. Retrying here would also spawn a second cloudflared
		// and earn a Cloudflare 429, so it must not be attempted.
		if errors.Is(err, tunnel.ErrSpawnInProgress) {
			writePlainError(w, http.StatusConflict, "A tunnel start is already in progress. Wait for it to finish instead of starting another.")
			return
		}
		// The dashboard shows this message in a toast that disappears; the
		// console log is the only place the full cause survives.
		log.Error("tunnel", "enable failed", "error", err, "shortId", req.ShortID, "mode", modeOf(req))
		writePlainError(w, http.StatusInternalServerError, err.Error())
		return
	}
	log.Info("tunnel", "enable succeeded", "tunnelUrl", res.TunnelURL, "publicUrl", res.PublicURL, "shortId", res.ShortID)

	// tunnelUrl is written as well as the flag because internal/auth reads it
	// to tell a request that arrived through the tunnel from one that arrived
	// through the LAN. The state file remains the live authority; this copy is
	// refreshed on every enable, which is the only moment the handler knows the
	// address without reading the file.
	_ = h.Repo.UpdateSettingsRaw(map[string]any{
		"tunnelEnabled":      true,
		"tunnelCustomDomain": req.CustomDomain,
		"tunnelUrl":          res.TunnelURL,
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success":        true,
		"tunnelUrl":      res.TunnelURL,
		"shortId":        res.ShortID,
		"publicUrl":      res.PublicURL,
		"mode":           res.Mode,
		"alreadyRunning": res.AlreadyRun,
	})
}

// modeOf reports which tunnel mode a request asks for, for logging. An empty
// token means quick tunnel, which is the default; a Cloudflare API token means
// auto-provisioning, which takes precedence because it creates the tunnel the
// connector token would otherwise name.
func modeOf(req tunnelEnableRequest) string {
	switch {
	case strings.TrimSpace(req.CFAPIToken) != "":
		return tunnel.ModeAuto
	case strings.TrimSpace(req.Token) != "":
		return tunnel.ModeNamed
	default:
		return tunnel.ModeQuick
	}
}

// tunnelSafetyGate refuses to expose the gateway while login or the API key is
// unconfigured. An internet-reachable dashboard on its default password is the
// one configuration that must never happen by accident.
func tunnelSafetyGate(raw map[string]any) error {
	requireLogin := true
	if v, ok := raw["requireLogin"].(bool); ok {
		requireLogin = v
	}
	requireAPIKey := false
	if v, ok := raw["requireApiKey"].(bool); ok {
		requireAPIKey = v
	}
	if !requireLogin {
		return errors.New("security required: enable \"Require login\" and set a custom password before activating the tunnel")
	}
	if !requireAPIKey {
		return errors.New("security required: enable \"Require API key\" before activating the tunnel")
	}
	return nil
}

// HandleTunnelDisable handles POST /api/tunnel/disable.
func (h *DashboardHandler) HandleTunnelDisable(w http.ResponseWriter, r *http.Request) {
	if err := tunnel.Disable(); err != nil {
		writePlainError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.Repo.UpdateSettingsRaw(map[string]any{
		"tunnelEnabled": false,
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{"success": true})
}

// HandleTunnelRepairOrigin handles POST /api/tunnel/repair-origin.
//
// It rewrites the tunnel's ingress rule so the origin points at this gateway's
// real port. The failure it fixes is invisible in the dashboard: the connector
// process is up, the hostname resolves, and the only symptom is a health-check
// timeout — because the ingress rule still names the port of whatever the
// operator ran before.
//
// Only a remotely-managed tunnel can be repaired here, because only that kind
// stores its configuration on Cloudflare where the API can reach it. A
// locally-managed tunnel keeps its ingress in a YAML file on the origin, and
// the error says so rather than reporting a generic failure.
func (h *DashboardHandler) HandleTunnelRepairOrigin(w http.ResponseWriter, r *http.Request) {
	raw, err := h.Repo.GetSettingsRaw()
	if err != nil || raw == nil {
		raw = map[string]any{}
	}

	token, _ := raw["tunnelCfApiToken"].(string)
	if strings.TrimSpace(token) == "" {
		writePlainError(w, http.StatusBadRequest,
			"repairing the origin needs the Cloudflare API token saved from Auto Setup — it is what authorises the change")
		return
	}

	hostname, _ := raw["tunnelCustomDomain"].(string)
	accountID, _ := raw["tunnelCfAccountId"].(string)
	zone, _ := raw["tunnelCfZone"].(string)
	if strings.TrimSpace(hostname) == "" {
		writePlainError(w, http.StatusBadRequest, "no public hostname is configured, so there is no ingress rule to repair")
		return
	}

	port := config.LoadConfig().Port
	if port <= 0 {
		port = 20130
	}

	opts := tunnel.CloudflareOptions{
		APIToken:  token,
		AccountID: accountID,
		Zone:      zone,
		Hostname:  hostname,
	}

	tunnelID, findErr := tunnel.FindTunnelIDByName(r.Context(), opts)
	if findErr != nil {
		writePlainError(w, http.StatusInternalServerError, fmt.Sprintf("could not find the tunnel on Cloudflare: %s", findErr.Error()))
		return
	}

	if err := tunnel.RepairTunnelIngress(r.Context(), opts, tunnelID, port); err != nil {
		log.Error("tunnel", "origin repair failed", "hostname", hostname, "port", port, "error", err)
		writePlainError(w, http.StatusInternalServerError, err.Error())
		return
	}

	log.Info("tunnel", "origin repaired", "hostname", hostname, "port", port, "tunnelId", tunnelID)
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success":  true,
		"hostname": hostname,
		"port":     port,
		"tunnelId": tunnelID,
	})
}

// HandleTailscaleCheck handles GET /api/tunnel/tailscale-check.
// Checks Tailscale installation, login state, and daemon status, matching upstream route.js.
func (h *DashboardHandler) HandleTailscaleCheck(w http.ResponseWriter, r *http.Request) {
	check := tailscaleCheckFn(r.Context())
	body := map[string]any{
		"installed":     check.Installed,
		"loggedIn":      check.LoggedIn,
		"platform":      runtime.GOOS,
		"brewAvailable": check.BrewAvailable,
		"daemonRunning": check.DaemonRunning,
	}
	if check.Installed {
		body["tunnelUrl"] = check.TunnelURL
	}
	handlerutil.WriteJSON(w, http.StatusOK, body)
}

// tailscaleEnableRequest is the optional body of POST /api/tunnel/tailscale-enable.
// An empty body keeps the interactive browser login, which is what an operator
// on a desktop expects.
type tailscaleEnableRequest struct {
	// AuthKey authenticates this machine without a browser. It is the only way
	// to bring a headless gateway up — a server, a container, or a Pi has
	// nowhere to open a login URL.
	AuthKey string `json:"authKey"`
}

// HandleTailscaleEnable handles POST /api/tunnel/tailscale-enable.
// Mirrors upstream enableTailscale: verifies login, triggers login flow if
// needed, and starts background Funnel.
//
// An auth key takes a different path from the interactive login: instead of
// returning a URL for the operator to visit, it authenticates the node
// directly and the enable continues straight to the funnel. That is what makes
// a headless gateway reachable at all.
func (h *DashboardHandler) HandleTailscaleEnable(w http.ResponseWriter, r *http.Request) {
	var req tailscaleEnableRequest
	if r.Body != nil {
		body, _ := io.ReadAll(io.LimitReader(r.Body, 16<<10))
		_ = json.Unmarshal(body, &req)
	}
	authKey := strings.TrimSpace(req.AuthKey)

	// A key supplied now is persisted so a re-enable after a restart does not
	// demand a browser again. Without it a headless gateway that loses its
	// session stays down until someone can reach one — exactly the situation
	// the key was meant to avoid.
	if authKey != "" {
		if err := h.Repo.UpdateSettingsRaw(map[string]any{"tailscaleAuthKey": authKey}); err != nil {
			log.Warn("tunnel", "could not persist tailscale auth key", "error", err)
		}
	} else if raw, sErr := h.Repo.GetSettingsRaw(); sErr == nil && raw != nil {
		authKey, _ = raw["tailscaleAuthKey"].(string)
	}

	res, err := tailscaleEnableFn(r.Context(), authKey)
	if err != nil {
		// A missing CLI, a logged-out daemon and a rejected key are the
		// operator's to fix; anything else is this process failing to run the
		// funnel it was asked for.
		status := http.StatusInternalServerError
		var keyErr *tunnel.AuthKeyError
		switch {
		case errors.Is(err, tunnel.ErrTailscaleMissing),
			errors.Is(err, tunnel.ErrTailscaleNotLoggedIn),
			errors.As(err, &keyErr):
			status = http.StatusBadRequest
		}
		log.Error("tunnel", "tailscale enable failed", "error", err)
		writePlainError(w, status, err.Error())
		return
	}

	switch {
	case res.NeedsLogin:
		// Not an error: the dashboard renders the login button from this URL.
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"success":    false,
			"needsLogin": true,
			"authUrl":    res.AuthURL,
		})
		return
	case res.FunnelNotEnabled:
		handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
			"success":          false,
			"funnelNotEnabled": true,
			"enableUrl":        res.EnableURL,
		})
		return
	}

	_ = h.Repo.UpdateSettingsRaw(map[string]any{
		"tailscaleEnabled": true,
		"tailscaleUrl":     res.TunnelURL,
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success":   true,
		"tunnelUrl": res.TunnelURL,
	})
}

// HandleTailscaleDisable handles POST /api/tunnel/tailscale-disable.
// Mirrors upstream disableTailscale: resets background funnel and clears settings.
func (h *DashboardHandler) HandleTailscaleDisable(w http.ResponseWriter, r *http.Request) {
	if err := tailscaleDisableFn(r.Context()); err != nil {
		writePlainError(w, http.StatusInternalServerError, err.Error())
		return
	}
	_ = h.Repo.UpdateSettingsRaw(map[string]any{
		"tailscaleEnabled": false,
		"tailscaleUrl":     "",
	})
	handlerutil.WriteJSON(w, http.StatusOK, map[string]any{
		"success": true,
	})
}
