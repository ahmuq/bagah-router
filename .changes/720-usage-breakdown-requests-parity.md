### Usage breakdown and requests table match the reference

Frontend parity pass on the two cards the dashboard stares at all day, against Cartethyia's
`UsagePage.tsx`.

**Breakdown**
- The dimension select became the reference's pill tab row — Model / Provider / Client / Client IP /
  Key, with the fork's Account and Endpoint splits riding the same row.
- Subtitle is now `N groups · X hits · Y% ok`. The ok split is real data: the sliding-window
  aggregate (`usage_window_cache`) counts failures per bucket — including the aging-out subtract,
  so a `24h` fold that advanced by deltas stays exact — and the response items carry
  `failedRequests`. Daily rollups written before the field existed carry no split; `% ok` hides for
  those windows instead of presenting a guessed 100%.
- Rows render hits **and** the ok count together with cost (orange) and tokens (purple) — the
  Costs/Tokens toggle is gone, the card now answers the question one way, like the reference. The
  body keeps the reference's fixed height with its own scroll (6 rows, then scroll), and the empty
  state uses the reference copy.

**Requests**
- Table collapsed to the reference's eight columns: Time (clock + ago lines), Provider / model,
  API Key (key, client name, masked address), Status, Tokens (`↑ in · ↓ out` over `C cached ·
  $cost`, RTK savings kept as a chip), TPS, TTFT, Done. The Account and per-metric columns moved
  into the cells where the reference puts them; account detail stays in the drawer.
- Status cell gained the code chip with the short reason vocabulary (200 OK, 429 RATE, 499 ABORT,
  …) tone-colored by family and a title carrying the full phrase plus a one-line explainer
  (`http-status.ts` port), and the surface-family line (OpenAI Completions / Anthropic Messages /
  …) from the recorded protocol.
- Filter chips carry full labels with counts, tone-colored, `200` pinned first, the rest under a
  `More · N` popover (native select removed), plus the legacy no-code error bucket.
- Rows that appeared in the last refresh flash the accent tint for 3s — the seed load never
  flashes, so a first paint does not read as an alarm.

Verified: `bun run build`, oxlint clean, `vet-svelte` at 69/69, `bun test` 646 pass, dist 4.8 MB
(JS 273 KB brotli), `go test ./internal/handlers/...` green.
