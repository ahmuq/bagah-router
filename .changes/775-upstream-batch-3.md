### Upstream batch 3: cache TTL, pricing rows, schema and compatibility fixes

Five upstream fixes plus the Claude cache-window feature, merged from
`luqman-v1/9router-go`. Each was applied against the fork's own architecture
rather than copied: where upstream had refactored a file the fork still carries
in its original shape, the behaviour was re-applied to the fork's version.

- **Selectable Claude prompt-cache TTL** (`#1121`). Head anchors were pinned to
  the 1-hour window, which bills a cache write at 2x input instead of 1.25x;
  measured request gaps are under five minutes for ~98% of traffic, so the longer
  window paid for almost nothing. The default is now 5m, and `claudeCacheTtl`
  (`5m` | `1h`) opts back in. The setting is read live through the token-saver
  config, so a save applies without a restart.
  - Anthropic reports a cache write both as a total and per window; both are now
    parsed on all four usage paths, stored in `usageHistory.tokens`, and shown in
    the request detail as `5m: N · 1h: N`. An upstream that omits the object
    leaves both at zero, so "not reported" stays distinct from "5m only".
  - `CalculateCost` prices the 1-hour share at 1.6x the 5-minute rate (2x input
    over 1.25x input). A caller that does not know the split passes zero and gets
    the previous behaviour.
  - The knob is a component (`web/src/components/quota/ClaudeCacheTtl.svelte`)
    mounted above the fork's flat quota card grid, not per provider group as
    upstream has it — this fork has no provider grouping to hang it on.
  - The fork parses settings inline in `GetSettings` rather than through
    upstream's per-section `settings_parse.go`, so the field is read there and
    only the two known windows are accepted: an unknown value would leave the
    anchors on 5m while the dashboard showed something else.
- **Pricing rows** (`#1147`, `#1148`). `gemini-4-*` gained a pattern ahead of
  `gemini-3-*` (it was falling through to the generic `gemini-*` row, and
  `gemini-4-argon*` cache-creation was 2 instead of 0.1875), and
  `claude-fable-5-1`, `claude-fable-5-2`, `claude-haiku-5-5` and `gpt-6.1-terra`
  gained flat rows so they stop inheriting a generic `claude-*` rate. The
  commandcode override for `claude-fable-5-1` cached pricing was corrected to
  1.00.
- **`~optional` in tool schemas** (`#1146`). Gemini rejects the whole request
  with `Unknown name "~optional"` when a nested schema node carries it; the
  cleanup list now strips it, alongside the existing `optional`. The regression
  test covers annotation keys inside `anyOf`/`oneOf` branches, which is where a
  merged-back copy would otherwise reintroduce the key.
- **No `br`/`zstd` in `Accept-Encoding`** (`#1150`). The runtime cannot decode
  either, so advertising them could earn a body the proxy cannot read. Grok
  dashboard validation and both DeepSeek Web paths now send `gzip, deflate`.
- **Name-addressed Codex function outputs** (`#1161`). The Codex backend accepts
  a `function_call_output` addressed by `name` with no preceding call. Inventing
  a `call_id` for it made the backend reject the turn with `No tool call found
  for function call output with call_id call_0`; such an item is now passed
  through instead of being given an id.
- **Codex CLI identity** (`#1149`) advertised as 0.167.1.

Also carried: `deepseek-v4-pro-max` / `-none` aliases (`#1142`). They resolve to
`deepseek-v4-pro` plus a thinking config, and are registered in the catalog. The
resolver has no production caller in this fork yet — nor upstream — so the alias
is catalog data until a consumer lands; it is not wired into routing, since that
would be a new behaviour rather than a port.

Skipped deliberately: Freebuff CLI spoofing, the Kenari provider, SOCKS5 proxy
pools, the commandcode-goat lane, and the antigravity parity batch. Those are
whole provider lanes or new subsystems, not fixes, and each needs its own port
rather than a merge.

Verified: `go test ./...` (all packages), `go test ./internal/integration
-tags=integration`, `bun test src` (657 pass), `bun run ratchet:svelte`
(69 = baseline), `make build`, then a live round trip of `claudeCacheTtl`
through `PATCH /api/settings` (5m → 1h → 5m, value persisted to the settings
row).
