package middleware

import (
	"context"
	"net/http"

	"9router/proxy/internal/auth"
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
