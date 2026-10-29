### Usage request log refreshes live

The Details table only changed on a filter, sort or page change: a request that had just landed
needed a manual reload to appear, while the KPI tiles, in-flight pill and chart around it were
live. It read as a broken page rather than as a deliberate choice.

- The existing 5s live poll now also refreshes the request table when the Details section is open
  (and its panel is visible): same page, same sort, same status filter.
- The refresh is **silent** — no "Loading requests…" flash over a table being read — and a failed
  tick keeps the rows in place and retries next tick.
- One poll in flight at a time; the stats read runs alongside so the status chips and the latency
  strip describe the same window as the table.
- New rows still trigger the 3s accent flash, so what changed is visible without diffing timestamps.

The Console Log page was already live (SSE); this is the Usage request table specifically.

Verified: `bun run build`, `vet-svelte` 69/69, `bun test` 646, oxlint clean, dashboard E2E 50/50
against a rebuilt binary.
