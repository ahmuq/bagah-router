### Ported upstream fixes (5)

Batch of five fixes from upstream `luqman-v1/9router-go`, cherry-picked onto
the fork:

- **#1448 OAuth login behind a reverse proxy** (`683fd4dc`): `proxy=1` on the
  Antigravity/`agy-acp` authorize request pins the Google loopback redirect to
  the gateway's listener port; the callback page records the code server-side
  and the modal polls it back cross-origin. Dashboard OAuth stopped working
  the moment the panel is served from anything other than `localhost:port`.
- **#1458 Antigravity Hydrogen quota for agy-acp** (`037c2f0b`): the usage
  panel now resolves an agy-acp connection's token from its `sourceConnection`
  (refreshing it there) and reads the same Google quota RPCs, so per-model
  rows show up for ACP lanes too. Hydrogen tiers and the Claude/Neon `max` and
  `xhigh` rows join the curated tracker list.
- **#1445 Claude long typed-tail cache** (`9882db71`): a conversation ending
  in a plain text user turn left the whole history past the last cache
  breakpoint, re-billing 80k–197k prompts at full price every request. Past a
  200 KB body the typed tail now takes the free marker slot; below it,
  nothing changes (paying 1.0x for one message beats writing 1.25x).
- **#1444 Gemini TTFT from request start** (`d144eece`): `handleGeminiStream`
  stamped its own clock, but it runs after the upstream answered with headers
  (up to 30s on this lane) — TTFT reported single-digit ms and client tokens/s
  came out ~20x too low. The request `start` is threaded through
  `forwardGeminiNativeRequest` and pinned by an assertion.
- **#1441 zcode glm-5.4 context window** (`17f21f85`): static capability row
  (1M/131072, zai thinking) plus a `zcode` → `zai-coding-plan` catalog alias,
  so the models.dev coding-plan feed's 1M entry wins over the `*glm-5*` 200k
  catch-all once loaded.

Verified: `go test ./...` 71 pkgs ok; `bun test web/src` 693 pass / 0 fail;
`make vet-svelte` 0 unresolved, 69 errors (= baseline).
