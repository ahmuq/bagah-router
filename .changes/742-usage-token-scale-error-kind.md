### Usage: token unit switch, status explainer and the failing-layer banner

- **TokenScaleSwitch**: the three token tiles (Input, Cached, Output) carry a unit chip that cycles
  Auto → K → M → B → Exact and mirrors the choice into `?scale=` (a shared URL keeps the unit).
  Scaling applies to the figure only; tooltips keep the exact count.
- **Failure classification**: failed rows now store `errorKind`/`errorLayer` — `client_aborted`
  (499 / cancelled), `upstream_http`, `rate_limited`, `permission_denied`, `gateway_error`,
  `request_failed` — and the list projection carries both.
- **Status explainer**: the status chip shows a hover/focus popover with the full phrase, the
  one-line explainer and `layer · kind`, instead of a bare title attribute.
- **Drawer banner**: a failed request opens with a danger banner naming the layer
  (Client / Upstream / Gateway) and the kind, so a 502 says *where* to look.

Verified: new `TestClassifyFailure` (six cases, including upstream vs gateway 502), full
`go test ./...`, `golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte`
69/69, `bun test` 646, oxlint clean, E2E 50/50.

Still open from the reference list (not in this pass): the Ban-user action with duration choices,
provider-billed credits (`N CR`), the per-row `(resolveMs)` sub-line, daily-window `% ok`, panel
width toggles, and URL sync for period/metric/dim.
