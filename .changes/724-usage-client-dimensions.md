### Usage: client / client-IP dimensions, and the maps the reference does not have

The usage breakdown now covers the caller side of the ledger, and the two
animated panels the reference console never had are gone.

- **Client IP is recorded at request time.** `middleware.ClientIP` resolves the
  caller once (socket peer, `X-Forwarded-For` only from a trusted proxy) and
  stores it on the context; the usage writer reads it there because the request
  is gone by the time a stream finishes, and writes it into the row's `meta` as
  `clientIp`. `clientKey` was already recorded (#365).
- **Two new breakdown dimensions**, `Usage by Client` (the masked caller key) and
  `Usage by Client IP`, served as `byClient` / `byClientIp`. Both are folded in
  the raw-window cache and in the `usageDaily` rollup, so the daily-shaped
  windows (Today, longer presets) answer them too; a row written before the
  address existed simply does not land in the IP bucket instead of being
  bucketed as "unknown".
- **Provider topology map and Combo flow are removed.** They exist only in this
  fork, the reference Usage page has neither, and the topology card was the
  largest thing on the page. Panel ids, row partners, presets, arrangement
  entries, rendering and both components are deleted; stored arrangements drop
  the unknown ids through the existing normalization.
- **Requests card** gained Provider and TPS columns beside Model, In/Out, Time
  and When, so the most recent traffic reads like the reference table without
  opening the details section.

Verification: `go test ./...` green (new aggregate test pins client/client-IP
buckets and the skip of address-less rows), `bun test ./src` 630 pass,
`make vet-svelte` 75 (baseline was 76), `bun run build`, `make build`, and a
Playwright pass: the dimension select offers all seven options, the topology
string no longer appears anywhere on the page, and the Requests table renders the
new columns.
