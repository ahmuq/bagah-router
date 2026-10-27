### Console: Overview, Model Lab, usage latency, and editable compatible-node limits

A first slice of the reference console's remaining features, plus the bug that
made a custom provider's context window uneditable.

- **Custom-provider limits were not editable** because the compatible-node branch
  renders its own model rows, and only the registry branch had the limits pair
  and the pencil. `ModelRowView.caps` now carries `contextWindow`/`maxOutput`/
  `limitsOverridden`, the compatible rows show them, and the same dialog edits
  them. Verified on a compatible node: 1.0M/128k → 64000/8000 → persisted.
- **The override endpoint now stores one correction under every identity a model
  can be addressed by** — the routed prefix (`bd`), the node id the dashboard
  stores custom rows under, and the canonical alias. Before, a save from the node
  page keyed the row by node id, so clearing it with the prefix reported success
  and left the override in place.
- **Overview page** (`/dashboard/overview`): gateway version, provider/connection
  counts, combo count, in-flight requests, today's requests/cost/tokens, P95
  latency and error rate, top providers by requests, and database size/row
  counts. Everything is read from endpoints that already existed; the 5 s poll is
  torn down with the component.
- **Model Lab** (`/dashboard/model-lab`): pick a published model, optional system
  prompt, temperature and max tokens, send one non-streaming request through
  `/v1/chat/completions`, and read the answer with elapsed time, output tokens
  and tok/s. The model list comes from `/v1/models` with the operator's key; when
  no key is stored the page offers an explicit "Create a Model Lab key" button
  instead of failing on Send. Verified: 102 models listed after creating the key.
- **Usage page**: the Requests card now carries a latency strip (TTFT / P50 /
  P95 / P99 + sample count) fed by a new `LatencySummarySince` fold over the
  retained request details, ok/error chips whose counts come from a new
  `UsageStatusCountsSince` aggregate, and a per-row duration column. Percentiles
  use nearest-rank, because interpolating a short window invents a latency no
  request observed.
- **Nav/TopBar**: Overview sits above Endpoint & Key, Model Lab after CLI Tools,
  each with its own title and description. `nav.test.ts` and the svelte-check
  baseline (77 → 76) were updated for the new rows.

Verification: `go test ./...` green, `bun test ./src` (633 pass), `make
vet-svelte` (76, one below the old baseline), `make build`, and a Playwright pass
over Overview, Model Lab (key + 102 models) and the provider pages in dark mode.
