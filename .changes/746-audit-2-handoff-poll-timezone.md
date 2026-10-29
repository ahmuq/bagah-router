### Second audit round: handoff privileges, live-poll races, timezone defaults

Findings from the post-fix audit, repairs and their tests:

**Handoff credentials (blocker).** The dashboard gate trusted only the stamped
`shareLinkCode`, so a handoff key already in a recipient's hands (created before the stamp, or
whose page was never reopened) stayed privileged — including for revoked/expired/purged links whose
lazy stamp could never run.
- `RequireDashboardAuth` now treats the **stored link as the authority**: a key revealed by any
  handoff entry is refused and stamped on the spot (auth cache invalidated). A test seeds the link
  without a stamp and hits the gate directly.
- Creating a handoff stamps after the link record is persisted and rolls the link back if stamping
  fails, so a failure cannot bar an operator key with no link left to release it.
- A second handoff for the same key is refused with 409 (the single stamp would be fought over by
  edit/revoke of either link).
- Purging the only handoff clears the stamp, so the key is not permanently excluded from the
  dashboard with nothing left to explain it. Covered by a new test.

**Operator surfaces on the engine group.** `RequireApiKey` admits any active key, and `SetupRoutes`
carries usage analytics, OAuth credential imports, headroom control and catalog-sync. Share and
handoff keys are now refused on those operator paths (`shareKeyBlocksOperator`), while chat turns
keep working; the handoff check reuses the link lookup so an unstamped key is still caught. Tests
cover chat (200) vs usage/oauth/headroom (403) for both stamped and revealed keys.

**Failure classification.** `classifyFailure` checked the upstream error before the status, so a
provider 429/401/403 always read `upstream_http` and a provider 504 could be labelled
`client_aborted`. Upstream errors are now classified by their own status (rate_limited /
permission_denied / upstream_http), deadline is `timeout · gateway`, and only 499/cancelled is the
client. The tests use real `upstreamError` values.

**Live details poll.** The 5s refresh could land a stale response after a page/filter change, never
cleared a lingering error banner, was gated on the Overview SSE effect (a Details-only arrangement
never polled), and ran an unbounded `COUNT(*)` every tick.
- A monotonic generation drops responses that are no longer current; a silent success clears the
  error banner.
- The poll is its own effect, so it no longer depends on `overviewLive`.
- Silent refreshes send `count=0`; the server serves the page via `GetRequestDetailsPageFast`
  without the count and the client keeps the total on screen.

**Timezone defaults.** The form state started at `'UTC'` while the server treats empty as
server-local, so the first unrelated save silently pinned an install from local to UTC and the
table clocks disagreed with the "Today" window. The form now starts empty, the shell passes the
stored value through unchanged, and an empty zone formats as the browser default (with a safe
fallback when a stale invalid zone throws).

**Branding and login edges.** `browserTitle`/`timezone` are validated on **write** (not only read),
`/api/branding` serves normalized values, the logout marker persists per session and a still-valid
cookie no longer silently re-enters after a logout, the login retry countdown stops its interval at
zero, and the background object URL is reactive so a video wallpaper appears on the login screen.

Verified: full `go test ./...` (new gate/operator/dup/purge/classification tests), dashboard E2E
50/50, `golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte` 69/69,
`bun test` 646, oxlint clean.

Known debt accepted for a later pass: the status popover is still clipped by the table scroll
container (title fallback works), manifest blob URLs are revoked lazily, daily-window `since` can
differ from the rollup's oldest date by a partial day, and `?scale=` is not preserved across
navigation.
