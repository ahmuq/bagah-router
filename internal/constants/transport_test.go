package constants

import (
	"net/http"
	"testing"
	"time"
)

func TestHTTPTransportConfig_NewTransport(t *testing.T) {
	cfg := HTTPTransportConfig{
		MaxIdleConns:          100,
		MaxIdleConnsPerHost:   50,
		IdleConnTimeout:       45 * time.Second,
		TLSHandshakeTimeout:   5 * time.Second,
		ExpectContinueTimeout: 2 * time.Second,
		ResponseHeaderTimeout: 30 * time.Second,
	}

	tr := cfg.NewTransport()
	if tr == nil {
		t.Fatal("expected non-nil transport")
	}

	if tr.MaxIdleConns != 100 {
		t.Errorf("expected MaxIdleConns=100, got %d", tr.MaxIdleConns)
	}
	if tr.MaxIdleConnsPerHost != 50 {
		t.Errorf("expected MaxIdleConnsPerHost=50, got %d", tr.MaxIdleConnsPerHost)
	}
	if tr.IdleConnTimeout != 45*time.Second {
		t.Errorf("expected IdleConnTimeout=45s, got %v", tr.IdleConnTimeout)
	}
	if tr.TLSHandshakeTimeout != 5*time.Second {
		t.Errorf("expected TLSHandshakeTimeout=5s, got %v", tr.TLSHandshakeTimeout)
	}
	if tr.ExpectContinueTimeout != 2*time.Second {
		t.Errorf("expected ExpectContinueTimeout=2s, got %v", tr.ExpectContinueTimeout)
	}
	if tr.ResponseHeaderTimeout != 30*time.Second {
		t.Errorf("expected ResponseHeaderTimeout=30s, got %v", tr.ResponseHeaderTimeout)
	}
}

func TestHTTPTransportConfig_Configure(t *testing.T) {
	tr := &http.Transport{}
	DefaultHTTPTransportConfig.Configure(tr)
	if tr.MaxIdleConns != DefaultHTTPTransportConfig.MaxIdleConns {
		t.Errorf("expected MaxIdleConns=%d, got %d", DefaultHTTPTransportConfig.MaxIdleConns, tr.MaxIdleConns)
	}
	if tr.MaxIdleConnsPerHost != DefaultHTTPTransportConfig.MaxIdleConnsPerHost {
		t.Errorf("expected MaxIdleConnsPerHost=%d, got %d", DefaultHTTPTransportConfig.MaxIdleConnsPerHost, tr.MaxIdleConnsPerHost)
	}
}

func TestHTTPTransportConfig_Configure_Nil(t *testing.T) {
	// Should not panic on nil transport
	DefaultHTTPTransportConfig.Configure(nil)
}

// TestDefaultIdleConnTimeoutIsCapped pins the keep-alive TTL cap: the idle
// connection pool must not hold dead sockets for 90s (upstream/edge idle
// windows drop idle sockets without a TCP RST; decolua/9router@963787f73).
func TestDefaultIdleConnTimeoutIsCapped(t *testing.T) {
	if got := DefaultHTTPTransportConfig.IdleConnTimeout; got != defaultKeepAliveTimeout {
		t.Errorf("expected IdleConnTimeout=%v (capped keep-alive TTL), got %v", defaultKeepAliveTimeout, got)
	}
}

// TestResolveKeepAliveTimeoutEnvOverride pins the FETCH_KEEPALIVE_TIMEOUT_MS
// override and its fallback on unset/invalid input.
func TestResolveKeepAliveTimeoutEnvOverride(t *testing.T) {
	t.Run("env override", func(t *testing.T) {
		t.Setenv("FETCH_KEEPALIVE_TIMEOUT_MS", "2500")
		if got := resolveKeepAliveTimeout(); got != 2500*time.Millisecond {
			t.Errorf("expected 2500ms, got %v", got)
		}
	})
	t.Run("unset falls back to default", func(t *testing.T) {
		t.Setenv("FETCH_KEEPALIVE_TIMEOUT_MS", "")
		if got := resolveKeepAliveTimeout(); got != defaultKeepAliveTimeout {
			t.Errorf("expected default %v, got %v", defaultKeepAliveTimeout, got)
		}
	})
	t.Run("invalid falls back to default", func(t *testing.T) {
		t.Setenv("FETCH_KEEPALIVE_TIMEOUT_MS", "not-a-number")
		if got := resolveKeepAliveTimeout(); got != defaultKeepAliveTimeout {
			t.Errorf("expected default %v, got %v", defaultKeepAliveTimeout, got)
		}
	})
	t.Run("non-positive falls back to default", func(t *testing.T) {
		t.Setenv("FETCH_KEEPALIVE_TIMEOUT_MS", "0")
		if got := resolveKeepAliveTimeout(); got != defaultKeepAliveTimeout {
			t.Errorf("expected default %v, got %v", defaultKeepAliveTimeout, got)
		}
	})
}

func TestResolveResponseHeaderTimeout(t *testing.T) {
	tests := []struct {
		name string
		raw  string
		want time.Duration
		ok   bool
	}{
		{name: "unset uses the config field", raw: "", want: 0, ok: false},
		{name: "zero is ignored", raw: "0", want: 0, ok: false},
		{name: "negative is ignored", raw: "-5", want: 0, ok: false},
		{name: "non-numeric is ignored", raw: "ten", want: 0, ok: false},
		{name: "milliseconds", raw: "600000", want: 10 * time.Minute, ok: true},
		{name: "above the ceiling is clamped", raw: "999999999", want: maxResponseHeaderTimeout, ok: true},
		{name: "overflowing value is clamped", raw: "9223372036855", want: maxResponseHeaderTimeout, ok: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(ResponseHeaderTimeoutEnv, tt.raw)
			got, ok := resolveResponseHeaderTimeout()
			if ok != tt.ok {
				t.Fatalf("resolveResponseHeaderTimeout() ok = %v, want %v", ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("resolveResponseHeaderTimeout() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestNewTransportAppliesResponseHeaderTimeoutOverride(t *testing.T) {
	t.Run("default config is overridden", func(t *testing.T) {
		t.Setenv(ResponseHeaderTimeoutEnv, "600000")
		tr := DefaultHTTPTransportConfig.NewTransport()
		if tr.ResponseHeaderTimeout != 10*time.Minute {
			t.Errorf("ResponseHeaderTimeout = %v, want 10m", tr.ResponseHeaderTimeout)
		}
	})

	t.Run("explicit value wins", func(t *testing.T) {
		t.Setenv(ResponseHeaderTimeoutEnv, "600000")
		tr := HTTPTransportConfig{ResponseHeaderTimeout: 30 * time.Second}.NewTransport()
		if tr.ResponseHeaderTimeout != 30*time.Second {
			t.Errorf("ResponseHeaderTimeout = %v, want the explicit 30s", tr.ResponseHeaderTimeout)
		}
	})

	t.Run("unset keeps the default", func(t *testing.T) {
		t.Setenv(ResponseHeaderTimeoutEnv, "")
		tr := DefaultHTTPTransportConfig.NewTransport()
		if tr.ResponseHeaderTimeout != DefaultResponseHeaderTimeout {
			t.Errorf("ResponseHeaderTimeout = %v, want %v", tr.ResponseHeaderTimeout, DefaultResponseHeaderTimeout)
		}
	})
}

func TestResolveMinimaxCodeResponseHeaderTimeout(t *testing.T) {
	tests := []struct {
		name    string
		minimax string
		shared  string
		want    time.Duration
		ok      bool
	}{
		{name: "both unset keeps the client's own timeout", minimax: "", shared: "", want: 0, ok: false},
		{name: "minimax unset falls back to the shared value", minimax: "", shared: "600000", want: 10 * time.Minute, ok: true},
		{name: "minimax wins over the shared value", minimax: "180000", shared: "60000", want: 3 * time.Minute, ok: true},
		{name: "empty falls back", minimax: "", shared: "120000", want: 2 * time.Minute, ok: true},
		{name: "zero falls back", minimax: "0", shared: "120000", want: 2 * time.Minute, ok: true},
		{name: "negative falls back", minimax: "-5", shared: "120000", want: 2 * time.Minute, ok: true},
		{name: "non-numeric falls back", minimax: "ten", shared: "120000", want: 2 * time.Minute, ok: true},
		{name: "above the ceiling is clamped", minimax: "999999999", shared: "", want: maxResponseHeaderTimeout, ok: true},
		{name: "overflowing value is clamped", minimax: "9223372036855", shared: "", want: maxResponseHeaderTimeout, ok: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv(MinimaxCodeResponseHeaderTimeoutEnv, tt.minimax)
			t.Setenv(ResponseHeaderTimeoutEnv, tt.shared)
			got, ok := ResolveMinimaxCodeResponseHeaderTimeout()
			if ok != tt.ok {
				t.Fatalf("ResolveMinimaxCodeResponseHeaderTimeout() ok = %v, want %v", ok, tt.ok)
			}
			if got != tt.want {
				t.Errorf("ResolveMinimaxCodeResponseHeaderTimeout() = %v, want %v", got, tt.want)
			}
		})
	}
}
