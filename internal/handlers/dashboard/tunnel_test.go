package dashboard

import (
	"context"
	json "encoding/json/v2"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"9router/proxy/internal/tunnel"
)

// isolateTunnelHost pins the tunnel package's data dir and replaces its
// Tailscale entry points for the duration of a test.
//
// Without it these handlers read and write the developer's real
// ~/.9router/tunnel, and the Tailscale paths shell out to their real daemon —
// where `tailscale up` and a funnel reset mutate state the operator owns.
// Stubbing at the package boundary rather than at the exec seam is deliberate:
// the exec-level logic is covered in internal/tunnel, and what is under test
// here is the HTTP mapping.
func isolateTunnelHost(t *testing.T, check func(context.Context) tunnel.TailscaleCheck,
	enable func(context.Context, string) (tunnel.TailscaleEnableResult, error),
	disable func(context.Context) error,
) {
	t.Helper()
	t.Setenv("DATA_DIR", t.TempDir())

	origCheck, origEnable, origDisable := tailscaleCheckFn, tailscaleEnableFn, tailscaleDisableFn
	tailscaleCheckFn = check
	tailscaleEnableFn = enable
	tailscaleDisableFn = disable
	t.Cleanup(func() {
		tailscaleCheckFn, tailscaleEnableFn, tailscaleDisableFn = origCheck, origEnable, origDisable
	})
}

// stubNoTailscale is the common case: nothing installed, nothing to call.
func stubNoTailscale(t *testing.T) {
	t.Helper()
	isolateTunnelHost(t,
		func(context.Context) tunnel.TailscaleCheck {
			return tunnel.TailscaleCheck{BrewAvailable: false}
		},
		func(context.Context, string) (tunnel.TailscaleEnableResult, error) {
			t.Fatal("must not enable tailscale when none is installed")
			return tunnel.TailscaleEnableResult{}, errors.New("unreachable")
		},
		func(context.Context) error {
			t.Fatal("must not disable tailscale when none is installed")
			return errors.New("unreachable")
		},
	)
}

func TestHandleTunnelEndpoints(t *testing.T) {
	// The tunnel state file is the authority for the live hostname, so without
	// an isolated DATA_DIR this test reads the developer's real tunnel and the
	// settings-fallback assertion below describes someone else's gateway.
	t.Setenv("DATA_DIR", t.TempDir())
	repo, cleanup := setupTestDB(t)
	defer cleanup()

	h := NewDashboardHandler(repo)
	stubNoTailscale(t)

	t.Run("TunnelStatus_Empty", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodGet, "/api/tunnel/status", nil)
		rec := httptest.NewRecorder()

		h.HandleTunnelStatus(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}

		var res struct {
			Tunnel struct {
				Enabled   bool   `json:"enabled"`
				TunnelURL string `json:"tunnelUrl"`
				Running   bool   `json:"running"`
			} `json:"tunnel"`
			Tailscale struct {
				Enabled bool `json:"enabled"`
			} `json:"tailscale"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal status response: %v", err)
		}

		if res.Tunnel.Enabled || res.Tunnel.Running {
			t.Errorf("expected tunnel to be disabled and not running initially")
		}
	})

	t.Run("TunnelStatus_WithSettings", func(t *testing.T) {
		_ = repo.UpdateSettingsRaw(map[string]any{
			"tunnelEnabled": true,
			"tunnelUrl":     "https://test.trycloudflare.com",
		})

		req := httptest.NewRequest(http.MethodGet, "/api/tunnel/status", nil)
		rec := httptest.NewRecorder()

		h.HandleTunnelStatus(rec, req)

		var res struct {
			Tunnel struct {
				Enabled         bool   `json:"enabled"`
				SettingsEnabled bool   `json:"settingsEnabled"`
				TunnelURL       string `json:"tunnelUrl"`
				Running         bool   `json:"running"`
			} `json:"tunnel"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal status response: %v", err)
		}

		// `enabled` is settingsEnabled AND a live connector. A settings flag
		// with no process is a dead tunnel, and the dashboard has to say so
		// rather than showing a green dot over nothing. `settingsEnabled` is the
		// raw flag, and that is the one the setting alone turns on.
		if !res.Tunnel.SettingsEnabled {
			t.Errorf("expected settingsEnabled to be true when the setting is on")
		}
		if res.Tunnel.Enabled || res.Tunnel.Running {
			t.Errorf("expected enabled and running to be false: no process was started")
		}
		if res.Tunnel.TunnelURL != "https://test.trycloudflare.com" {
			t.Errorf("unexpected tunnel URL: %s", res.Tunnel.TunnelURL)
		}
	})

	t.Run("TunnelEnable_RefusesWithoutSecuritySettings", func(t *testing.T) {
		// The tunnel publishes the gateway to the internet; starting one while
		// the dashboard accepts unauthenticated requests is the configuration
		// that must never happen by accident, so the handler refuses before
		// touching cloudflared.
		req := httptest.NewRequest(http.MethodPost, "/api/tunnel/enable", nil)
		rec := httptest.NewRecorder()

		h.HandleTunnelEnable(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400, got %d", rec.Code)
		}

		var res struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal error response: %v", err)
		}
		if res.Error == "" {
			t.Errorf("expected non-empty error message")
		}
	})

	t.Run("TunnelDisable_Success", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/tunnel/disable", nil)
		rec := httptest.NewRecorder()

		h.HandleTunnelDisable(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}

		var res struct {
			Success bool `json:"success"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal disable response: %v", err)
		}
		if !res.Success {
			t.Errorf("expected success=true")
		}
	})

	t.Run("TunnelRepairOrigin_NeedsAPIToken", func(t *testing.T) {
		req := httptest.NewRequest(http.MethodPost, "/api/tunnel/repair-origin", nil)
		rec := httptest.NewRecorder()

		h.HandleTunnelRepairOrigin(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400 without a Cloudflare API token, got %d (%s)", rec.Code, rec.Body.String())
		}
	})
}

func TestHandleTailscaleCheck(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := NewDashboardHandler(repo)

	t.Run("NotInstalled", func(t *testing.T) {
		stubNoTailscale(t)

		req := httptest.NewRequest(http.MethodGet, "/api/tunnel/tailscale-check", nil)
		rec := httptest.NewRecorder()
		h.HandleTailscaleCheck(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d", rec.Code)
		}
		var res struct {
			Installed bool `json:"installed"`
			LoggedIn  bool `json:"loggedIn"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal check response: %v", err)
		}
		if res.Installed || res.LoggedIn {
			t.Errorf("installed=%v loggedIn=%v, want both false when no binary is present", res.Installed, res.LoggedIn)
		}
	})

	t.Run("LoggedIn", func(t *testing.T) {
		isolateTunnelHost(t,
			func(context.Context) tunnel.TailscaleCheck {
				return tunnel.TailscaleCheck{Installed: true, DaemonRunning: true, LoggedIn: true, TunnelURL: "https://gw.tailnet.ts.net"}
			},
			func(context.Context, string) (tunnel.TailscaleEnableResult, error) {
				return tunnel.TailscaleEnableResult{}, nil
			},
			func(context.Context) error { return nil },
		)

		req := httptest.NewRequest(http.MethodGet, "/api/tunnel/tailscale-check", nil)
		rec := httptest.NewRecorder()
		h.HandleTailscaleCheck(rec, req)

		var res struct {
			Installed bool   `json:"installed"`
			LoggedIn  bool   `json:"loggedIn"`
			TunnelURL string `json:"tunnelUrl"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal check response: %v", err)
		}
		if !res.Installed || !res.LoggedIn {
			t.Errorf("installed=%v loggedIn=%v, want both true", res.Installed, res.LoggedIn)
		}
		if res.TunnelURL != "https://gw.tailnet.ts.net" {
			t.Errorf("tunnelUrl = %q, want the node's DNS name", res.TunnelURL)
		}
	})
}

func TestHandleTailscaleEnable(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := NewDashboardHandler(repo)

	t.Run("NotInstalledIsAClientError", func(t *testing.T) {
		isolateTunnelHost(t,
			func(context.Context) tunnel.TailscaleCheck { return tunnel.TailscaleCheck{} },
			func(context.Context, string) (tunnel.TailscaleEnableResult, error) {
				return tunnel.TailscaleEnableResult{}, tunnel.ErrTailscaleMissing
			},
			func(context.Context) error { return nil },
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tunnel/tailscale-enable", nil)
		rec := httptest.NewRecorder()
		h.HandleTailscaleEnable(rec, req)

		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected status 400, got %d", rec.Code)
		}
		var res struct {
			Error string `json:"error"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal error response: %v", err)
		}
		if res.Error == "" {
			t.Error("expected non-empty error message")
		}
	})

	t.Run("NeedsLoginIsNotAnError", func(t *testing.T) {
		// Installed but logged out is a flow with a next step, not a failure:
		// the dashboard renders its login button from this URL, so upstream
		// answers 200 with needsLogin. Collapsing it into a 400 breaks that.
		isolateTunnelHost(t,
			func(context.Context) tunnel.TailscaleCheck { return tunnel.TailscaleCheck{Installed: true} },
			func(context.Context, string) (tunnel.TailscaleEnableResult, error) {
				return tunnel.TailscaleEnableResult{NeedsLogin: true, AuthURL: "https://login.tailscale.com/a/abc123"}, nil
			},
			func(context.Context) error { return nil },
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tunnel/tailscale-enable", nil)
		rec := httptest.NewRecorder()
		h.HandleTailscaleEnable(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200 for a logged-out daemon, got %d (%s)", rec.Code, rec.Body.String())
		}
		var res struct {
			Success    bool   `json:"success"`
			NeedsLogin bool   `json:"needsLogin"`
			AuthURL    string `json:"authUrl"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal enable response: %v", err)
		}
		if res.Success || !res.NeedsLogin {
			t.Errorf("want success=false and needsLogin=true, got success=%v needsLogin=%v", res.Success, res.NeedsLogin)
		}
		if res.AuthURL != "https://login.tailscale.com/a/abc123" {
			t.Errorf("authUrl = %q, want the URL reported by the package", res.AuthURL)
		}
	})

	t.Run("FunnelNotEnabledPointsAtTheConsole", func(t *testing.T) {
		isolateTunnelHost(t,
			func(context.Context) tunnel.TailscaleCheck { return tunnel.TailscaleCheck{Installed: true} },
			func(context.Context, string) (tunnel.TailscaleEnableResult, error) {
				return tunnel.TailscaleEnableResult{FunnelNotEnabled: true, EnableURL: "https://login.tailscale.com/f/funnel"}, nil
			},
			func(context.Context) error { return nil },
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tunnel/tailscale-enable", nil)
		rec := httptest.NewRecorder()
		h.HandleTailscaleEnable(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		var res struct {
			Success          bool   `json:"success"`
			FunnelNotEnabled bool   `json:"funnelNotEnabled"`
			EnableURL        string `json:"enableUrl"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal enable response: %v", err)
		}
		if res.Success || !res.FunnelNotEnabled || res.EnableURL == "" {
			t.Errorf("got success=%v funnelNotEnabled=%v enableUrl=%q", res.Success, res.FunnelNotEnabled, res.EnableURL)
		}
	})

	t.Run("SuccessPersistsTheEndpoint", func(t *testing.T) {
		isolateTunnelHost(t,
			func(context.Context) tunnel.TailscaleCheck { return tunnel.TailscaleCheck{Installed: true} },
			func(context.Context, string) (tunnel.TailscaleEnableResult, error) {
				return tunnel.TailscaleEnableResult{Success: true, TunnelURL: "https://gw.tailnet.ts.net"}, nil
			},
			func(context.Context) error { return nil },
		)

		req := httptest.NewRequest(http.MethodPost, "/api/tunnel/tailscale-enable", nil)
		rec := httptest.NewRecorder()
		h.HandleTailscaleEnable(rec, req)

		if rec.Code != http.StatusOK {
			t.Fatalf("expected status 200, got %d (%s)", rec.Code, rec.Body.String())
		}
		var res struct {
			Success   bool   `json:"success"`
			TunnelURL string `json:"tunnelUrl"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("unmarshal enable response: %v", err)
		}
		if !res.Success || res.TunnelURL != "https://gw.tailnet.ts.net" {
			t.Errorf("got success=%v tunnelUrl=%q", res.Success, res.TunnelURL)
		}

		raw, err := repo.GetSettingsRaw()
		if err != nil {
			t.Fatalf("GetSettingsRaw: %v", err)
		}
		if raw["tailscaleEnabled"] != true || raw["tailscaleUrl"] != "https://gw.tailnet.ts.net" {
			t.Errorf("settings not persisted: %v", raw)
		}
	})
}

func TestHandleTailscaleDisable(t *testing.T) {
	repo, cleanup := setupTestDB(t)
	defer cleanup()
	h := NewDashboardHandler(repo)

	var resets int
	isolateTunnelHost(t,
		func(context.Context) tunnel.TailscaleCheck { return tunnel.TailscaleCheck{Installed: true} },
		func(context.Context, string) (tunnel.TailscaleEnableResult, error) {
			return tunnel.TailscaleEnableResult{}, nil
		},
		func(context.Context) error { resets++; return nil },
	)

	_ = repo.UpdateSettingsRaw(map[string]any{
		"tailscaleEnabled": true,
		"tailscaleUrl":     "https://gw.tailnet.ts.net",
	})

	req := httptest.NewRequest(http.MethodPost, "/api/tunnel/tailscale-disable", nil)
	rec := httptest.NewRecorder()
	h.HandleTailscaleDisable(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected status 200, got %d", rec.Code)
	}
	if resets != 1 {
		t.Errorf("funnel reset ran %d times, want exactly 1", resets)
	}

	var res struct {
		Success bool `json:"success"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
		t.Fatalf("unmarshal disable response: %v", err)
	}
	if !res.Success {
		t.Error("expected success=true")
	}

	raw, err := repo.GetSettingsRaw()
	if err != nil {
		t.Fatalf("GetSettingsRaw: %v", err)
	}
	if raw["tailscaleEnabled"] != false || raw["tailscaleUrl"] != "" {
		t.Errorf("settings not cleared: %v", raw)
	}
}
