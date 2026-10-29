### Usage timezone setting (UTC / WIB / WITA / WIT)

Usage reporting followed the server process clock, so a WIB operator on a UTC host saw "Today"
start at 07:00 local and hour labels off by seven hours, with no way to change it.

- New setting **`timezone`** (Settings → Display → "Usage timezone"): **Server local (default)**,
  **UTC**, **Asia/Jakarta (WIB)**, **Asia/Makassar (WITA)**, **Asia/Jayapura (WIT)**,
  Asia/Singapore, Asia/Tokyo. Empty keeps the old server-local behaviour, so existing installs do
  not change; an unparseable stored name falls back to UTC rather than to the host zone.
- The zone drives the Usage windows and labels via `usageLocation(repo)`:
  - "Today" starts at local midnight in the chosen zone (stats, request-details window and the
    chart's anchored window);
  - hourly chart bucket labels are formatted in that zone;
  - the requests table clock and the drawer's started/ended timestamps format with the chosen
    `timeZone` (`formatLocalTimestamp(ts, tz)`), independent of the viewer's browser zone.
- Daily rollups stay keyed by UTC date (they always were); the 7d/30d chart keeps bucketing on
  that same clock so a label never points at a neighbouring rollup row. Token-quota/limiter
  windows remain UTC — the setting is about reporting, and the UI text says so.

Verified: new `TestUsageLocationFollowsSettings` (default = server local, explicit WIB resolves and
shifts 00:00Z to 07:00) and `TestUsageLocationFallsBackOnInvalidZone`; full `go test ./...`
(including the pre-existing token-fallback test that caught the first, UTC-by-default attempt),
`golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte` 69/69,
`bun test` 646, oxlint clean, dashboard E2E 50/50.
