### Upstream sync batch 8 — cloaking follow-ups, pricing, transport and catalog

Synced from `luqman-v1/9router-go` up to `ab8b3d07` (2026-12-16). Ported:

- **Claude cloaking / Antigravity identity follow-ups** — keep CC native tool names
  unsuffixed when cloaking (#2590), strip the remaining agent-fingerprint prompt
  rows (#2591), rewrite the OpenClaw identity to the Antigravity sentence (#2607).
- **Claude billing** — Claude mythos rows, corrected cached rates and the Haiku
  long-context tier (#2603); keep the Claude identity block first on OAuth nodes (#2585).
- **Pricing** — Codex `[1m]`/`-review` suffix fallback, GPT-6.2/6.3 rates and
  long-context tiers (#2575): `LongContextPricing`, `CalculateCost` tier switch,
  `stripPricingSuffix`.
- **Routing** — a stored combo outranks a model alias of the same name (#2548);
  balance-dead keys held out on the billing window by message (#2376).
- **Transport** — total connect time bounded per upstream attempt (#2375):
  `DefaultConnectTimeout` (45s), `connect_budget.go`; proxy pool / walk tests
  updated to unwrap transport wrappers via `ProxyURLForTarget`.
- **Streams** — codex queued requests stay failover-safe until the overload
  arrives (#2586); stream success kept when the client cancels after
  `message_stop` (#2572).
- **Search** — failure locks scoped so search cannot take chat offline (#2544).
- **Runtime** — `/health` (and `/api/health`) answers 503 once the drain began (#2415).
- **TokenSaver** — system prompt injection format-safe and idempotent (#2549);
  bulk-enable label honest about unknown quota and refetches after toggle (#2397).
- **Catalog** — Xiaomi MiMo v2.6 family (#2622), commandcode
  `google/gemini-4-carbon` + `claude-fable-5-2` on the cmc lane (#2610),
  MiniMax-M3.1-Flash CN (#2583), Cursor Grok account catalog ids (#2602),
  commandcode CLI version 1.96.1 (#2580), OpenCode Muse Ember / Muse Wonder on
  the Responses lane (#2587, 7d6b5440) incl. `stop` omission for Muse Ember 1.1 Free.

Deferred (depend on upstream subsystems not present in this fork, recorded per
upstream-sync practice): Claude compaction-model routing (#2599) needs the
`autoCompactWindow` / `ModelLimits` clientconfig chain; the `/v1/...` write
idempotency keys (#2542), per-user pricing overlay (#2413), log rotation
(#2545), PII payload sanitization (#2569) and the remaining BYOK providers are
features left for a later batch.

Verified: `go build ./...`, `go vet ./...`, `go test ./...` (75 packages ok),
integration suite ok, `bun test src` 816 pass, `bun run ratchet:svelte` 65
(errors unchanged, 0 unresolved), `bun run build` ok.
