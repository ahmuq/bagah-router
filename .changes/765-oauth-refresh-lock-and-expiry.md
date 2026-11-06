### Refresh races can no longer log an account out

A refresh token is single-use at most providers. Two callers refreshing the same
connection at once — a chat request and a "Test Connection" click — send the same
token, the loser gets `refresh_token_reused`, and the account is parked as
`reauth_required` until the operator signs in again. `DedupRefresh` already
collapsed callers holding the *same* refresh token, but the dashboard probe
refreshes through its own path and could not see that flight, so it raced it.

- `internal/proxy/oauth/singleflight.go` adds a per-connection refresh lock
  (`WithRefreshLock`, upstream `68ec9f0b`) plus a 10-second outcome memo. The
  probe (`connection_probe.go`) and both chat refresh paths
  (`gemini_handler.go`, lazy and forced) now take that one lock, and a caller
  that queued behind a completed wave adopts its result instead of replaying the
  token. The memo expires, unlike upstream's slot which hands the same token to
  every later caller; the refresh must be able to happen again at the next
  expiry.
- `internal/providers/oauth.go`: `IsExpired()` now treats an absent `expiresAt`
  as **not** expired (upstream `3ec13f2d`). It previously forced a refresh on
  every request for a connection whose token was stored without an expiry, and a
  grant without a refresh token then failed and was parked as
  `reauth_required` — the "Claude logs itself out" symptom.

Verified: `go test ./internal/handlers/chat/ ./internal/handlers/dashboard/
./internal/providers/ ./internal/proxy/oauth/` green, including the existing
singleflight-collapse tests (10 concurrent callers → exactly one exchange, each
caller keeps its own token on failure), new lock/memo tests under `-race`, and a
table test pinning the empty-expiry semantics.
