### Share page and Model Lab match the reference

Two surfaces rebuilt against Cartethyia's reference: the public `/share/<code>` page and the Model
Lab's reasoning control.

**Share page** — the reference layout, top to bottom:
- Policy hero: `SHARED ACCESS / ENROLLMENT|KEY`, the link's name, the expiry chip, and the
  **Lifetime / Daily / Monthly** quota rows drawn from the family's real ledger numbers — a limited
  row lays a red "used" fill over a green track and reads `used / limit tokens`; a window without a
  limit stays green and reads "unlimited". Rate-limit chips (RPM / TPM / concurrency) ride under it.
- The public contract now carries the reference's field names (`name`, `keyPrefix`,
  `dailyLimit`, `monthlyLimit`, `oneTimeLimit`, `requestsPerMinute`, `maxConcurrentRequests`,
  `modelInfo` with capability flags, `notes`, `sharePopup`) on top of the fork's own keys, so the
  page and any older template both read.
- **Base URL** + **Your API key** as the two-column pair; the key panel keeps the reference's
  reading — enrollment mints once under the recipient's name hint and is persisted per link in
  localStorage (restored on reload while the link is valid), handoff reveals the key with a
  copy/save pair and the "anyone holding the URL can read it" warning.
- Operator **notes** render verbatim (title / subtitle / body) when set.
- **Stats & activity**: collapsed by default, refreshed on a 10 s poll — KPI tiles (requests, last
  hour, tokens, today/month, errors, recipients + active-24h), the 24-hour token strip (fixed 24
  ascending buckets so quiet hours hold the axis), top models and top client IPs. Backed by the new
  `ShareFamilyStats` ledger fold scoped to the link's own key masks; client addresses arrive masked.
- **Model access**: Raw / Grouped tabs, copy-all, and per-model cards with the catalog's capability
  icons (reasoning / vision / tool call / web search), `ctx`/`out` limits from the same capability
  chain the catalog uses, and a **live streaming Test** — TTFT and total measured against
  `/v1/chat/completions` with the shared key.
- Link creation accepts the new policy fields (daily/monthly/one-time limits, notes) and issue
  applies the lifetime budget through the key's existing `tokenQuota` engine. Daily/monthly windows
  are displayed against real usage; windowed cut-off at the middleware is not wired yet — flagged
  honestly rather than silently unenforced.

**Model Lab**: a Thinking select beside Temp/Max tokens — off (model default), minimal, low,
medium, high, x-high, max — sending `reasoning_effort` on the turn, with a tooltip noting that an
unsupported level is answered by the provider's own default. The lab shows what the provider does,
not what we hope.

Verified: `go build`, `go test ./internal/handlers/ ./internal/db/` green, `bun run build`,
`vet-svelte` at baseline 69, `bun test` 646 pass, oxlint clean, dist 4.8 MB.
