### Claude login stops asking claude.ai for a redirect it does not support

Clicking Login on the Claude provider sent the browser to
`claude.ai/oauth/authorize` with `redirect_uri=<dashboard host>/callback`, and
claude.ai answered **“Authorization failed — Redirect URI
https://<host>/callback is not supported by client.”** The client id is Claude
Code's, and that client has exactly one registered redirect URI; the dashboard
origin was never going to work, on localhost or on a public domain.

- `internal/handlers/oauth/pkce.go`: the `claude` provider now pins
  `https://console.anthropic.com/oauth/code/callback`, the same value Claude
  Code uses, for both the authorize and exchange legs. The exchange handler
  already strips the `#state` suffix the console page appends to the code.
- `web/src/lib/oauth-handoff.ts` + `ProviderDetailView.svelte`: the dashboard
  sends the registered value, and the modal's second step now says the browser
  shows an authorization code to paste back rather than a callback URL. The
  popup lands on the console page (not the dashboard), so the auto-handoff
  cannot complete this flow by itself — the paste is the completion.
- Tests: the authorize-response test pins the URL-encoded registered redirect,
  and the redirect-resolution table now expects the fixed value for Claude even
  when a dashboard URI is offered (codex keeps its loopback URI; gitlab still
  derives from the request host).

Verified live: `GET /api/oauth/pkce/authorize?provider=claude` on the running
gateway returns `host=claude.ai` with
`redirect_uri=https://console.anthropic.com/oauth/code/callback`; the token
endpoint answers `invalid_grant` for a dummy code, confirming it accepts that
redirect shape and the client id. Web: 645 tests pass, `bun run build` and
`svelte-check` 69 = baseline.
