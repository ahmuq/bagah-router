### feat: port /v1/rerank, usage export and Uptime Kuma heartbeat

Ports the three remaining slices of upstream `a832c429` (#848). The budget
enforcement slice from the same commit was already present.

**`/v1/rerank`.** `MediaHandler.HandleRerank` follows the embeddings handler's
structure — model resolution, per-key access gate, connection pick, provider
auth and static headers, proxy-pool egress, usage logging. `buildRerankURL`
derives the lane from whichever spelling the connection was saved with, and the
route is registered next to `/embeddings` (the request logger strips `/v1/`).
Usage is logged under `/v1/rerank`.

**Usage export.** `GET /api/usage/export?format=csv|json&period=<window>`
streams the requestDetails ledger as a downloadable attachment. It walks the
same paged reader (`GetRequestDetailsPaged`) and the same `detailsSince` period
resolver the dashboard uses, so the export cannot disagree with the UI. Rows are
written one at a time — CSV header first, JSON array streamed — with a hard
100,000-row ceiling and an explicit truncation line rather than a silent stop.
Registered in both `SetupRoutes` (engine group) and `SetupDashboardRoutes`
(dashboard group), matching upstream.

**Uptime Kuma heartbeat.** `internal/uptime` pushes `GET <pushURL>/up` on a
timer. Configuration is read once per tick (the push decision and the next
interval share one snapshot), never cached, so a dashboard change takes effect
without a restart; an unconfigured monitor is a no-op and a failed push is
logged and dropped. `SettingsData` gains `uptimeKumaEnabled`,
`uptimeKumaPushUrl` and `uptimeKumaInterval` (parsed in `GetSettings`), and
`startUptimeHeartbeat` runs the loop on the shutdown context.

Upstream: `a832c429` (#848).
