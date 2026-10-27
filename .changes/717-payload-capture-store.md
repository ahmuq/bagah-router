### Payload capture store for the Usage drawer

Port of Cartethyia's bounded, durable payload telemetry (`src/observability/payload-capture.ts` +
`payload-store.ts`): each request may now store one frame holding up to four verbatim body surfaces —
what the client sent, what the gateway sent the provider, what the provider answered, and what the
client received — with the combined budget consumed in drawer order and a stored body that did not
fit replaced by a truncation marker quoting its original size.

- New `internal/payloadcapture` package: settings-gated holder (`mode`: none/metadata/full — off by
  default, fail-closed on unknown values; `depth`: 64 KiB / 1 MiB / 8 MiB combined budgets), a single
  bounded writer goroutine (32 items / 64 MiB backlog, drop-then-report `failed_backlog`), gzip+base64
  frame lines in an append-only `.jsonl` directory (`<data dir>/payloads`, `PAYLOAD_CAPTURE_DIR`
  override), sha256-verified reads, and liveness-aware file pruning that only drops a file once no
  live reference can point into it.
- New `telemetryPayloads` reference table (`internal/db/telemetry_payloads.go`): bodies never touch
  SQLite; rows address file bytes by `(file, offset, length)` with a checksum. TTL per frame
  (default 1 h, clamp 1 min–7 d).
- Wired into the chat pipeline: entry handlers plant the holder, each fallback attempt resets the
  forwarding stages (so a retry's frame never bleeds into the previous attempt's), `forwardRequest`
  records the translated provider request, stream/JSON paths record provider and client bodies, and
  failures carry the upstream error body. Success and failure request-detail rows now carry a
  `payload` summary (`state`, `stages`, `expiresAt`, `signals`) plus tool-call/image/attachment
  signal counts.
- Settings surface: `payloadCaptureMode`, `payloadCaptureDepth`, `payloadCaptureRetentionMinutes`
  flow through the existing settings write path; a new Settings card shows mode/depth/retention plus
  live disk usage and a "Reclaim now" action.
- New dashboard endpoints: `GET /api/usage/request-details/{id}/payload` (also on the engine group),
  `GET /api/payloads/stats`, `POST /api/payloads/reclaim`.
- The prune loop runs on its own 10-minute tick (not the 6-hour retention loop) so an hour's TTL
  cannot grow into seven hours of disk on the small box; a quiet indexed count keeps the idle tick
  at one seek.
- Usage rows: the 3-icon capture display became the reference's four stage icons
  (`payload.stages` bits: 1 client request, 2 provider request, 4 provider response, 8 client
  response) with the legacy `capture` bits as fallback.
- Request drawer: four collapsible payload panels ("1. Client Request (Input)" … "4. Client
  Response (Final)") with byte sizes, truncation markers, signal chips and capture-state explainer
  for absent frames.

Privacy posture: bodies are stored verbatim — redacting a captured body would make it
indistinguishable from a body that was really sent. The mode switch and the retention window are
the controls; `mode: none` is the default and stores nothing.

Verified: new `internal/payloadcapture` unit tests (budget drop order, truncation markers, signal
counts, store write/read/prune round-trip, backlog rejection), full `go test` on touched packages,
`make test-integration` (only the two failures that already fail on `main`), `bun run build`,
`make vet-svelte` at baseline.
