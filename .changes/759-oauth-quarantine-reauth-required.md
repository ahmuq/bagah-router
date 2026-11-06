### fix(oauth): quarantine dead Codex/OpenAI OAuth grants instead of retrying them

A connection whose OAuth grant the provider revoked answered every refresh with
a terminal rejection, and the router kept spending a refresh call on it from the
request path, the dashboard's quota panel and the background refresher until the
token endpoint rate-limited the whole egress IP. The grant cannot be repaired by
asking again, so the account is now quarantined instead:

- **The rejection is recorded as terminal.** `RecordConnectionOAuthFailure`
  takes the error, not just its message, and asks `providers.IsRefreshGrantDead`:
  a 401, or a 400 whose body names `invalid_grant` / `refresh_token_reused`
  (`invalid_request`, `unrecoverable_refresh_error`) means only a re-login can
  fix the account.
- **The account is marked, not just parked.** A dead grant stamps the row
  `testStatus: reauth_required` alongside the existing `oauthLockedUntil`
  cooldown, so the dashboard reports "re-auth required" for it instead of
  showing a healthy-looking account that cannot connect. Any other failure (a
  403, a 5xx, a transport error) still parks the account without changing the
  status: it is no evidence the credential is gone.
- **The chat path parks 400 dead grants too.** `parkRejectedOAuthAccount` used
  to recognise only 401, so providers that answer a revoked refresh token with
  400 `invalid_grant` spent a refresh call on every request. It now uses the
  same dead-grant rule as the dashboard.
- **The quarantine is released once the credential works.** A successful
  background refresh, or any other successful refresh, clears the park and the
  `reauth_required` marker, so a re-logged-in account returns to rotation on the
  next tick. The account is already skipped by routing while parked, so the
  background refresher no longer re-spends a refresh on it.

The change is additive to the connection data blob — no schema change — so
existing rows keep working: a row without `testStatus` simply has nothing to
clear.

Verified with table-driven tests over the terminal versus non-terminal
rejections in the repository layer (401 / 400 `invalid_grant` / 400
`refresh_token_reused` set `reauth_required`, 403 does not, clearing removes
it) and over both chat refresh entry points (both park on 400 dead grants, do
not park on `invalid_scope` or a 5xx), plus a chat test that asserts the row
carries `reauth_required` while parked and loses both the park and the marker
after a successful refresh.
