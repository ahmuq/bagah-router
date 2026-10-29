### Fix: the Overview requests table still needed a refresh

The live refresh added for the request table only ran in the **Details** section. Usage's default
landing view is **Overview**, which renders the same table under `overview.recent` — so that is the
table almost everyone sees first, and it kept its old behaviour.

- The poll now runs for either section that shows the table: Overview (`overview.recent`) or
  Details (`details.requests`), respecting each panel's visibility.
- 5s ticks stay silent and count-free; every sixth tick (30s) refreshes the total too, so the
  header's "N entries" catches up without running an unbounded `COUNT(*)` on every tick.
- Stats polling stays on the Overview SSE timer, and Details polls its own counts/latency, so no
  window is refreshed twice per tick.

Verified: `bun run build`, `vet-svelte` 69/69, `bun test` 646, oxlint clean, E2E 50/50 against a
rebuilt binary.
