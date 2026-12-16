package constants

import (
	"net/http"
	"os"
	"strconv"
	"time"
)

// HTTPTransportConfig encapsulates connection pooling and timeout configurations
// for upstream HTTP transports in reverse proxying and streaming workloads.
type HTTPTransportConfig struct {
	// MaxIdleConns controls the maximum number of idle (keep-alive) connections across all hosts.
	MaxIdleConns int

	// MaxIdleConnsPerHost controls the maximum idle (keep-alive) connections to keep per-host.
	// Go standard library defaults this to 2, which causes connection thrashing under high concurrency.
	MaxIdleConnsPerHost int

	// IdleConnTimeout is the maximum amount of time an idle (keep-alive) connection will remain idle before closing itself.
	IdleConnTimeout time.Duration

	// TLSHandshakeTimeout specifies the maximum amount of time waiting to wait for a TLS handshake.
	TLSHandshakeTimeout time.Duration

	// ExpectContinueTimeout specifies the amount of time to wait for a server's first response headers
	// after fully writing the request headers if the request has an "Expect: 100-continue" header.
	ExpectContinueTimeout time.Duration

	// ResponseHeaderTimeout specifies the amount of time to wait for a server's response headers after fully writing the request.
	ResponseHeaderTimeout time.Duration
}

// defaultKeepAliveTimeout caps how long an idle keep-alive socket may be held in
// the pool. Upstream/edge idle windows (Cloudflare, AWS Global Accelerator /
// NVIDIA NIM) drop idle sockets without a TCP RST; a pool that outlives that
// window hands the next request a poisoned socket. Matches upstream
// decolua/9router@963787f73 (DEFAULT_KEEPALIVE_TIMEOUT_MS).
const defaultKeepAliveTimeout = 4 * time.Second

// resolveKeepAliveTimeout reads FETCH_KEEPALIVE_TIMEOUT_MS (milliseconds) and
// caps the idle-connection TTL at that value; an unset, empty or invalid value
// falls back to defaultKeepAliveTimeout. Matches upstream's envMs override.
func resolveKeepAliveTimeout() time.Duration {
	if raw := os.Getenv("FETCH_KEEPALIVE_TIMEOUT_MS"); raw != "" {
		if ms, err := strconv.Atoi(raw); err == nil && ms > 0 {
			return time.Duration(ms) * time.Millisecond
		}
	}
	return defaultKeepAliveTimeout
}

// DefaultResponseHeaderTimeout is how long the chat transport waits for an
// upstream's response headers. A large prompt can spend minutes in prefill
// before the upstream sends the first byte, so this is a bound against a dead
// connection, not a generation budget. Overridable with
// FETCH_CONNECT_TIMEOUT_MS (upstream parity); see resolveResponseHeaderTimeout.
const DefaultResponseHeaderTimeout = 2 * time.Minute

// ResponseHeaderTimeoutEnv names the operator override for
// DefaultResponseHeaderTimeout, in milliseconds. Upstream decolua/9router reads
// the same variable for its fetch connect timeout.
const ResponseHeaderTimeoutEnv = "FETCH_CONNECT_TIMEOUT_MS"

// DefaultConnectTimeout bounds the total connect phase of one upstream
// attempt: the dial, a proxy CONNECT and the TLS handshake together. Once
// RoundTrip returns with response headers the deadline is cancelled, so a
// slow stream is never cut.
const DefaultConnectTimeout = 45 * time.Second

// MinimaxCodeResponseHeaderTimeoutEnv names the operator override for the
// MiniMax Code regions' response-header wait, in milliseconds. Both regions
// (minimax-code, minimax-code-global) can hold response headers until
// generation finishes, which outlives the shared bound, so the operator
// raises the wait for those lanes instead of weakening it for every provider.
const MinimaxCodeResponseHeaderTimeoutEnv = "MINIMAX_CODE_RESPONSE_HEADERS_TIMEOUT_MS"

// maxResponseHeaderTimeout keeps a typo from turning the dead-connection guard
// into an effectively unbounded wait.
const maxResponseHeaderTimeout = 30 * time.Minute

// DefaultHTTPTransportConfig defines the high-throughput production defaults for
// upstream LLM reverse-proxy connections.
var DefaultHTTPTransportConfig = HTTPTransportConfig{
	MaxIdleConns:          256,
	MaxIdleConnsPerHost:   128,
	IdleConnTimeout:       resolveKeepAliveTimeout(),
	TLSHandshakeTimeout:   10 * time.Second,
	ExpectContinueTimeout: 1 * time.Second,
	ResponseHeaderTimeout: DefaultResponseHeaderTimeout,
}

// envTimeoutMS reads a whole number of milliseconds from name and returns
// (value, true) when it holds a positive one. An unset, empty, non-numeric or
// non-positive value means "use the caller's own default", and a value above
// the ceiling is clamped rather than honoured.
func envTimeoutMS(name string) (time.Duration, bool) {
	raw := os.Getenv(name)
	if raw == "" {
		return 0, false
	}
	ms, err := strconv.Atoi(raw)
	if err != nil || ms <= 0 {
		return 0, false
	}
	maxMS := int(maxResponseHeaderTimeout / time.Millisecond)
	if ms > maxMS {
		return maxResponseHeaderTimeout, true
	}
	return time.Duration(ms) * time.Millisecond, true
}

// resolveResponseHeaderTimeout reads FETCH_CONNECT_TIMEOUT_MS (milliseconds)
// and returns (value, true) when it holds a positive whole number.
func resolveResponseHeaderTimeout() (time.Duration, bool) {
	return envTimeoutMS(ResponseHeaderTimeoutEnv)
}

// ResolveMinimaxCodeResponseHeaderTimeout reads
// MINIMAX_CODE_RESPONSE_HEADERS_TIMEOUT_MS (milliseconds) and falls back to
// FETCH_CONNECT_TIMEOUT_MS when unset/empty/invalid/non-positive.
func ResolveMinimaxCodeResponseHeaderTimeout() (time.Duration, bool) {
	if timeout, ok := envTimeoutMS(MinimaxCodeResponseHeaderTimeoutEnv); ok {
		return timeout, true
	}
	return resolveResponseHeaderTimeout()
}

// Configure applies the connection pool and timeout settings to an existing *http.Transport.
func (c HTTPTransportConfig) Configure(t *http.Transport) {
	if t == nil {
		return
	}
	t.ForceAttemptHTTP2 = true
	t.MaxIdleConns = c.MaxIdleConns
	t.MaxIdleConnsPerHost = c.MaxIdleConnsPerHost
	t.IdleConnTimeout = c.IdleConnTimeout
	t.TLSHandshakeTimeout = c.TLSHandshakeTimeout
	t.ExpectContinueTimeout = c.ExpectContinueTimeout
	t.ResponseHeaderTimeout = c.ResponseHeaderTimeout
}

// NewTransport instantiates a fresh *http.Transport with these settings applied and Proxy: nil.
func (c HTTPTransportConfig) NewTransport() *http.Transport {
	t := &http.Transport{
		Proxy: nil,
	}
	c.Configure(t)
	if c.ResponseHeaderTimeout == DefaultResponseHeaderTimeout {
		if timeout, ok := resolveResponseHeaderTimeout(); ok {
			t.ResponseHeaderTimeout = timeout
		}
	}
	return t
}
