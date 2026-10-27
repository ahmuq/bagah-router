### Traffic chart metrics (Requests / Cached) and the Usage card's live headline

The two gaps left in the usage page's top row: the traffic card only plotted tokens or cost, and the
KPI card only knew what the window had already recorded.

**Traffic chart**
- `/api/usage/chart` buckets now carry `requests` and `cached` next to `tokens`/`cost` — hourly
  buckets count ledger rows and sum `cachedTokens`; daily buckets read the rollup's existing
  `requests`/`cachedTokens` fields.
- The card's switch gained **Requests** and **Cached** alongside Tokens and Costs, with the
  subtitle naming the active metric (`Requests per hour`, …). The area, aria labels, peak/total
  line and tooltip all plot the selected metric; the per-family split and cost row stay on the
  Tokens mode only, because the family split exists only for tokens.
- The period picker gained the reference's **1h / 6h / 12h** presets (the server already parsed
  custom `<n>h` windows for both stats and chart).

**Usage card**
- The headline is now `"<window> · N calls · X tokens · avg <duration>"`; `avgDurationMs` comes
  from the latency fold over requestDetail rows (mean of total completion times), so it shares the
  same source as the latency bar's percentiles.
- The Requests tile's detail line reports what is happening **now**: `N in flight from M IPs` from
  the live stream (falls back to "Gateway calls in this window" when idle, sing/plural handled).

Verified: full `go test ./...`, `golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`,
`vet-svelte` 69/69, `bun test` 646, oxlint clean; live smoke — `period=6h` returns six buckets with
`requests`/`cached` fields, and `period=1h` reports `avgDurationMs` from real traffic.
