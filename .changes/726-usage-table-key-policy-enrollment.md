### Requests table parity, key policy at creation, enrollment share links

- **The Overview's Requests card is the paged table**, not a twenty-row
  preview. It reuses the Details table with `embedded`, so it carries the
  outcome chips, the latency strip (TTFT/P50/P95/P99 + samples), the drawer,
  provider/IP masking, and the live in-flight pill with the models in its
  tooltip. The Details section renders the same component.
- **Sorting is server-side and allowlisted.** `?sort=`/`?dir=` accept
  timestamp, provider, model, status, api-key/client, client IP, TTFT, duration,
  TPS, prompt/completion/cached tokens and cost; an unknown key falls back to
  newest-first. TPS sorts by `completion / duration` in SQL, so the order is not
  limited to the rows on screen. The pager's page size comes from the loader
  (20), which fixes a pager that believed it was 50 and could skip a page.
- **Mask provider / mask IP** are switches on the table: a provider renders as
  "Mysterious" and an address keeps only its network part (the stored key is
  already masked). Both columns appear in the table and the drawer.
- **Process health moved to the bell** in the topbar: a popover with uptime,
  RSS, CPU, goroutines, platform/Go version/pid and the update badge, fetched on
  open. The Overview card is gone, so the page no longer polls process metrics
  all day.
- **Creating a key sets its policy before it is handed out** — RPM, TPM,
  concurrency and an allowed-model list (one per line, `prefix*` supported),
  applied through the existing policy and allowlist setters. A failure after the
  row exists is reported as "key created, limits not saved" rather than leaving
  a stray key silently.
- **Share links are enrollment links now**: the link carries policy (models,
  limits, expiry) and the recipient mints its own key on `/share/<code>`,
  copy-once. Creating the key applies the link's allowlist, rate limits and
  expiry; revoking the link stops further keys. No existing secret travels in
  the link or the public response.

Verification: `go test ./...` green (new enrollment test asserts policy
inheritance and revocation; sort/filter and client-dimension tests unchanged),
`bun test src scripts` 646 pass, `bunx oxlint --deny-warnings` clean,
`make vet-svelte` 75 = baseline, `make build`, and a Playwright run: table with
13 sortable headers and chips, provider masking, health popover, a key created
with rpm 30 + a model allowlist, and a guest enrollment that issued a working
`sk-…` key and read `/v1/models` with it.
