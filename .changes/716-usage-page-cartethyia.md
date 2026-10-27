### Usage page: Cartethyia's metric / breakdown / traffic layout

The Usage overview was rebuilt to the structure Cartethyia's console uses, so the
page reads as one window of traffic instead of a stack of unrelated cards. Data
sources, the period selector, the panel arrangement and the live SSE stream are
unchanged.

- **One "Usage" card** carries the five metric tiles (Requests, Input, Cached,
  Output, Est. cost) under a header that repeats the window and the request
  count, through the new `lib/ui/StatCard.svelte` (10px uppercase tone-coloured
  label, monospace tabular figure, one line of context).
- **Breakdown became a ranked bar list** instead of a sortable table: each group
  is a row whose fill is proportional to the largest group in the window, with
  hits, cost and tokens right-aligned in mono. The dimension picker and the
  Costs/Tokens switch moved into the card header. A table reads like an audit
  log; this panel answers "who carried the traffic".
- **Traffic is a card with a metric switch** in its header (Tokens/Costs) and now
  starts expanded — it is the page's primary visual, not an optional panel. The
  chart itself is one accent area (theme token, gradient fill) instead of six
  stacked family hues: the per-family split stays in the pointer readout, the
  table view and the breakdown card, where it can be read as numbers.
- **Breakdown and Traffic share one row** while both are visible and adjacent
  (`USAGE_PANEL_ROW_PARTNERS`), and fall back to full-width blocks when an
  operator separates them in the arrangement. The default order now places them
  directly under the KPI row, before the provider map and the request list, which
  is the order the reference page uses.
- **Recent requests is a card** with a header and subtitle (count), replacing the
  bare panel, and its table follows the new type scale.
- **Topology empty state** moved to the bottom of its panel: centred, it landed on
  top of the router-core label and produced two overlapping strings.

Verification: `cd web && bun test src/lib` (326 pass, including a new pairing case
in `usagePanelPlan.test.ts`), `bun run build` (CSS 137 KB raw / 21.6 KB gzip, JS
1.36 MB / 350 KB gzip), `make vet-svelte` (77 errors = baseline), `make build`,
and a Playwright pass against a gateway seeded with 80 `usageHistory` rows: dark
and light, Today and Last 7 days, confirming the tiles, the ranked bars and the
traffic chart draw from the same window.
