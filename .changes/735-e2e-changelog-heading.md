### Fix the dashboard E2E root failure: changelog dialog heading

The `Dashboard E2E` CI step failed on `picking a menu entry runs the verb`: it clicks the
"Change Log" menu entry and waits for a heading named **"Changelog"**, and no such heading ever
appeared. The dialog's heading had regressed to "Change Log" (two words), so the locator matched
nothing and the test timed out; the other three failures in that job were cascades from the shared
page dying, not separate bugs.

The modal heading now reads "Changelog" again — the menu item keeps its "Change Log" label, which
the sibling assertion in the same file pins, and the test's comment already documents the intended
one-word heading.

Verified: `bun test e2e/unifiedControls.test.ts` 10/10 and the full dashboard suite
`bun test e2e/` — 50 pass, 0 fail across 12 files (quota tracker, proxy pool and provider
connections included, so no cascade remains). `bun run build` clean.
