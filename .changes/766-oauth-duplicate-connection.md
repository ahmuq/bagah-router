### Re-adding an account no longer inserts a second row for it

`POST /api/connections` inserted unconditionally, so adding an account that was
already connected produced a second row. That is not cosmetic: account fallback
walks connections in order and locks the failing one per model, so a duplicate
makes the router fall back to the same account's quota and lock it twice.

- `internal/providers/identity.go` reads a stable account identity from the
  credential — GitHub's numeric user id (then login, then email), Antigravity's
  Google email, a CodeBuddy JWT `sub`, and any access token that is a JWT with a
  `sub` claim. Providers without a stable identity (`kiro`, `cloudflare-ai`,
  `openai-compatible-*`) are deliberately left alone: many connections there are
  legitimate, and collapsing them would destroy working accounts.
- The create handler refuses a collision with `409 {"code":"duplicate"}` naming
  the row that already holds the account, or rewrites that row in place when the
  caller sends `replace: true` — keeping its id and priority and clearing the
  model locks that described the old token (upstream `68ec9f0b`).

Limitation, stated rather than hidden: OAuth flows that persist server-side
(Claude PKCE, device flows) derive the connection id from the credential hash,
so a re-login that mints a new token still creates a new row. Upstream has the
same gap, and closing it needs a stable account id that those flows do not
store — Claude's access token is opaque, not a JWT. The dashboard create path
and any client that posts through it are covered.

Verified: identity table tests (GitHub, Antigravity, CodeBuddy, unknown, nil),
`SameIdentity`, duplicate lookup against a real SQLite repo, and an HTTP test
that the second POST returns 409 with `existingId`/`identityKind` while
`replace: true` returns 200, keeps one row, and stores the new payload.
