### agy-acp: the official CLI as a transport

A third way to serve Antigravity models, next to the HTTP `antigravity`
provider. Instead of the gateway speaking Google's internal API itself, the
gateway spawns the official `agy` CLI as a subprocess and drives it over the
Agent Client Protocol (newline-delimited JSON-RPC on stdio). The traffic that
reaches Google is produced by Google's own client — there is nothing to
fingerprint, because there is nothing to fake.

- **Provider id `agy-acp`** (alias `agcpy`), strictly separate from
  `antigravity`: its own executor, model roster (explicit — no cross-provider
  aliasing), and a `agy-acp://acp/stdio` base that no HTTP client dials.
- **Multi-account** with an isolated 0600 credential dir per connection and a
  bounded worker pool. No auto-failover between accounts by default.
- **Shared auth with an existing antigravity connection** via
  `sourceConnection` (refreshed in place) or copied tokens — no re-login
  needed when the HTTP connection already holds a Google grant.
- **Login in the dashboard** (`b173e8cd`): Providers → Antigravity CLI (ACP) →
  Connect Google Account, a consent-URL modal with the loopback redirect, and
  an exchange endpoint that upserts the agy-acp-only credential row.
- **Failover that actually advances** (`c0af0429`): agy 1.5.x reports fatal
  faults ("⚠ failed to construct executor…", "⚠ needs sign-in…") as ordinary
  `agent_message_chunk` text with `end_turn`, which billed as HTTP 200 and
  never moved the account loop. Turn-leading banner text is now buffered and
  converted into a classified error (auth/quota/policy/502, all retryable);
  real output streams unbuffered once it diverges from the banner shape.
  Verified upstream live: sabotaged account 1 + healthy account 2 → account 2
  served the turn.

**Operational requirement**: the `agy` binary must be installed on the host
(PATH or `AGY_PATH`); without it the provider's connections report a binary
error instead of dialling anything. Each connection is one subprocess, so RSS
scales with concurrent accounts — measured before assuming it fits a small
box. The upstream project itself ships this with a ToS-risk notice; carrying
it here is the operator's call.

Carrying-over notes from the port: upstream's generated
`provider_registry.go` (Category display metadata) was dropped — this fork's
dashboard reads the hand-maintained catalogues directly, and the agy-acp rows
there (capabilities, aliases, models) were applied instead. Duplicate
executor registrations in `init.go` were not taken (HEAD already registers
vertex and perplexity-web).

Verified: `go test ./...`, oauth/proxy-oxygen/providers suites, 687 web tests,
svelte ratchet at baseline, 5/5 CGO_ENABLED=0 cross targets.
