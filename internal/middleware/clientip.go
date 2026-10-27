package middleware

import (
	"context"
	"net/http"
	"sync"
	"time"

	"9router/proxy/internal/auth"
	"9router/proxy/internal/db"
)

// clientIPKey carries the resolved caller address from the transport to the
// usage ledger, which is written after the response has been streamed and no
// longer has the *http.Request.
type clientIPKey struct{}

// ClientIP resolves the caller once per request and stores it on the context.
//
// Resolution is the same one the login limiter uses: the socket peer, with
// X-Forwarded-For honoured only when the peer is a trusted proxy. Without a
// resolver the ledger would record 127.0.0.1 for every request behind a local
// reverse proxy, which is worse than not recording it at all.
func ClientIP(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ip := auth.ResolveClientIP(r, auth.DefaultTrustedProxies(), false, nil)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), clientIPKey{}, ip)))
	})
}

// ClientIPFromContext returns the address ClientIP stored, or "".
func ClientIPFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	if ip, ok := ctx.Value(clientIPKey{}).(string); ok {
		return ip
	}
	return ""
}

// gatewayPausedCache keeps the invoke switch off the request path's hot loop:
// one settings read per second, not one per request.
var gatewayPausedCache struct {
	mu    sync.Mutex
	at    time.Time
	value bool
}

func gatewayPaused(repo *db.Repo) bool {
	gatewayPausedCache.mu.Lock()
	defer gatewayPausedCache.mu.Unlock()
	if time.Since(gatewayPausedCache.at) < time.Second {
		return gatewayPausedCache.value
	}
	gatewayPausedCache.value = repo.GetGatewayPaused()
	gatewayPausedCache.at = time.Now()
	return gatewayPausedCache.value
}

// RequireGatewayActive answers 503 while the global invoke switch is on. It is
// mounted before the key gate so every caller sees the same maintenance
// answer, and it never deletes or disables anything.
func RequireGatewayActive(repo *db.Repo) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if gatewayPaused(repo) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = w.Write([]byte(`{"error":{"code":"gateway_paused","message":"The gateway is paused by the operator.","type":"service_unavailable"}}`))
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
