### Upstream sweep: 38 fixes applied as-is

Everything upstream had that still applies cleanly to this fork was taken
straight from `luqman-v1/9router-go` at `7bc4a9ef`, without hand-editing: 36
fixes and 2 perf commits. The sweep ran each commit in isolation — apply, build,
otherwise discard — so what landed is what the fork's shape already matched.

By area: `translator` 7, `executor` 3, `providers` 2, `opencode` 2, `oauth` 2,
`dashboard` 2, `combo` 2, `antigravity` 2, and one each in `chat`, `claude`,
`codex-image`, `clitools`, `deepseek-web`, `headroom`, `kiro`, `models`,
`model-health`, `nvidia`, `proxy`, `tokensaver`, `usage`, `web`,
`xiaomi-tokenplan`, plus two lint/dead-code cleanups.

The ones that change behaviour a client can see:

- **A Responses turn cut mid tool-arguments ends as `incomplete`** rather than
  being closed as a finished turn.
- **`blank-text` thinking and `redacted_thinking` survive a Claude passthrough**
  — they were dropped, and a client that replays them needs them present.
- **Zed's 403 context-window refusal is recognised as a model-fit error**, so a
  combo advances to the next member instead of failing the turn.
- **Codex and Responses streaming cache and reasoning tokens are retained** in
  the usage record; they were only counted on non-streamed turns.
- **NVIDIA NIM reasoning aliases are normalised**, so a client's
  `reasoning_effort` reaches the model instead of being stripped.
- **Unservable legacy media is stripped from history before forwarding**, which
  is what a provider rejects outright when an old image no longer has a fetcher.
- **A custom node's lane is appended to its baseUrl prefix** instead of replacing
  the prefix.
- **The API key mask keeps the secret's length**, so a short key and a long one
  no longer produce the same fixed-width dot run.
- **Escape closes only the topmost dialog**, not every open one.
- **`tokensaver` and `tokensaver`-adjacent paths use deterministic JSON
  marshaling**, which is what DeepSeek's prefix cache keys on.
- **The free messages lane keeps the legacy `/inference/v1` prefix**, and the
  device-flow `slow_down` backoff is honoured with debounced polling.

Also carried: the [DONE] sentinel fixes for both the passthrough stream and the
OpenCode execute bridge, DSML markup scrubbed on no-tools paths, the Hermes/OMP
fingerprint rewrite that stops a false 429, minimax-code Claude replies
translated for OpenAI clients, `n` stripped from a Claude body, and the token-plan
catalogue brought to its current list.

One test arrived needing a seam from a lane that is not ported
(`ResetOpenCodeRetryCooldownForTesting`, from the abuse-cooldown work); the two
calls are removed, because with no cooldown state there is nothing for a test to
leak. The regression it pins — an upstream that emits `finish_reason` and
`[DONE]` with no blank line between them — is real and passes through the
production router.

### What the sweep could not take: 99 fixes

Those conflict because the fork's file has diverged structurally, not because the
fix is wrong. The recurring blockers, in order of how many they hold back:

- The `internal/thinking` package, now ported, still gates a handful whose
  surrounding functions were refactored differently here.
- The Gemini lane: long-decode continuation hops, the first-event watchdog and
  OAuth parking are features this fork never had, and they interleave with the
  reasoning-cache isolation fix (`#1187`).
- The OpenCode retry/cooldown chain (`#1048`, `#1246`): cache-key refactor,
  `maxOpencodeStealthClients`, paid-zen auth.
- The proxy-pool walk (`#1231`, `#1228`) and the media dial-address fix
  (`#1249`), which needs the antigravity 404 table.
- The antigravity roster cache (`#1236`), on which several other antigravity
  fixes depend.
- `deepseek_web_toolbinding.go` (`#1170`, `#1179`), a file this fork does not
  have.

Those need a lane-level port rather than a cherry-pick, and are left recorded
here rather than applied blind.

Verified: `go test ./...`, `go test ./internal/integration -tags=integration`,
`CGO_ENABLED=0` build for every `CROSS_TARGETS` pair, `bun test src` (687 pass),
`bun run ratchet:svelte` (69 = baseline), `bun run build`.
