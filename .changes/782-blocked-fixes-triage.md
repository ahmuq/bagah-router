### Two more fixes off the blocked list

- **A request never carries both `max_tokens` and `max_completion_tokens`**
  (`#766`). A custom OpenAI-compatible node answers 400 — the upstream repro is a
  GPT model behind a GitHub-models backend, which is exactly the shape this fork
  serves through its own provider nodes. A client may spell either field, so when
  both are present the explicit `max_completion_tokens` wins and `max_tokens` is
  dropped; when neither is sent the upstream default stands. The gate is the wire
  the body is in, not the client endpoint: a `/v1/responses` client is converted
  to Chat Completions before this point, so gating on the endpoint left the pair
  on the wire for the lane that reported it.
- **The changelog-fragment check ignores `README.md`**, so the `.changes/`
  instructions file is no longer counted as a pending entry.

One blocked fix turned out to be already answered by this fork's own shape:
`#878`'s OAuth fast-path race does not exist here — the refresh path is already
serialised by `oauth.WithRefreshLock` with a shared outcome memo and singleflight
per connection, so there is no fast path left to race.

Still blocked, by subsystem rather than by difficulty:

- **The unified thinking normalisation** (`#1095`, and the Gemini thought-summary
  and reasoning-alias fixes): needs `translator.FilterToOpenAIFormat` plus the
  post-alias `wireModel` this fork does not carry; the normaliser is the hub the
  rest plugs into.
- **The Gemini lane** (`#1187`, `#1221`, `#1159`): long-decode continuation hops,
  the first-event watchdog and OAuth parking are features never ported here.
- **The OpenCode retry chain** (`#1048`, `#1246`): cooldown state, cache-key
  refactor, `maxOpencodeStealthClients`, paid-zen auth.
- **The proxy-pool walk** (`#1231`, `#1228`) and the media dial-address fix
  (`#1249`), which needs the antigravity 404 table.
- **The antigravity roster cache** (`#1236`) and the four fixes stacked on it.
- **`deepseek_web_toolbinding.go`** (`#1170`, `#1179`): the file does not exist
  here.
- **The Codex session/allowlist work** (`#767`, `#941`, `#1199`): each depends on
  the one before it, and the first introduces the session header this fork has no
  injection point for.

Verified after this batch: `go test ./...`, `go test ./internal/integration
-tags=integration`, `CGO_ENABLED=0` for every `CROSS_TARGETS` pair, `bun test src`
(687 pass), `bun run ratchet:svelte` (69 = baseline).
