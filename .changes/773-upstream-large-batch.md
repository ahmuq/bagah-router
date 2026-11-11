### Upstream sync: agentic token saver, provider lanes, SSO, model lifecycle, media pools, custom JSON

A large batch, ported in three waves. Every commit below is upstream's; the
adaptations are listed because the fork's shapes differ in ways a future sync
will meet again.

**Wave 1 — small fixes, all cherry-picked clean**

- `0fae18fe` deepseek-web accepts `thinking` as an object or a bool. The
  envelope typed it as `bool`, so the Anthropic-shaped `{"type":"enabled"}`
  the thinking pass writes failed the whole decode and the turn 502'd before
  any upstream call.
- `391f25ce` groq pins `reasoning_format: parsed` for gpt-oss JSON mode.
- `6d123a1f` the Responses passthrough strips `client_metadata`.
- `64c156db` `response_format` is carried onto Gemini native structured output.
- `baf97a9d` Kiro sends the default profile ARN for Builder ID / social
  connections that have none.
- `ae9edbed` Claude quota resets that land between auto-ping ticks are caught
  on the next read instead of waiting for the schedule.
- `05a90f5a` the token saver compacts agentic context against the model's own
  budget instead of a flat line cap.

**Wave 2 — features and lifecycle**

- `42d85cba` models distinguish a permanent `gone`/`retired` record from a
  transient `cooldown` (5 minutes, never overwriting a permanent record), and
  the combo pill renders "Cooling down" rather than claiming the model died.
- `5445d055` Antigravity onboarding sends the client platform enum that matches
  the host, instead of always claiming Windows/amd64.
- `9fcf048f` `POST /v1/images/edits` (multipart and JSON), taken whole because
  this tree never carried `image_edits.go`; it needs only `forwardMediaRequest`,
  which was already here.
- The key policy modal now edits the period budget (spend in USD converted to
  integer micros, token ceiling, window, alert percentage, hard cutoff) beside
  the live readout from the previous batch.
- `dc16f64f` OIDC and SAML login flows, plus a fail-closed local password
  reset. The login screen already rendered the SSO buttons from
  `/api/auth/status`, so no UI change was needed; the new routes are
  `/api/auth/oidc/{start,callback}`, `/api/auth/saml/{start,acs}` and the
  admin-only `/api/auth/{oidc,saml}/test` probes.

**Wave 3 — larger features**

- `916da774` the Gemini `/v1beta` surface, Ollama model listing and CORS on
  health.
- `6adedaed` per-model weights for round-robin rotation. Adapted: the fork parses
  settings inline rather than through upstream's split `settings_parse_maps.go`
  (that file also imports an `internal/thinking` package this tree does not
  have), so the weight/timeout parsing was folded into the existing
  `comboStrategies` block, and the combination lane keeps its own
  combo-to-combo chain instead of upstream's older traversal.
- `fff171d3` connections carry a media switch (`mediaEnabled`, `isMediaActive`,
  `disabledKinds`) so image/video/TTS traffic can be routed to a different
  account than text. Adapted: the incoming branch rewrote the connection
  resolver and the dashboard sanitizer against upstream's session-affinity and
  service-kind scaffolding; the fork keeps its resolver and gained only the
  media filter, the `serviceKind` read (empty for text), the pinned-connection
  check, `filterConnectionsForServiceKind`, and the dashboard fields. The
  upstream test's fixture (`setupMediaTestDB`) does not exist here, so it uses
  `setupEmbeddingsTestDB` with a real `db.Repo`.
- `d4e197f0` custom JSON API provider nodes: a node whose `apiType` is
  `custom-json` carries a request template and headers, and its executor is
  chosen per connection rather than by provider registry. Adapted: the
  terminality flag lives where the fork's combo loops need it, the executor
  lookup goes through `executorFor`, upstream's `timeoutGate`/`FirstTokenGrace`
  belongs to a combo-timeout commit this tree does not carry (so that clause is
  absent), and the missing `isCompatibleNodeProviderID` predicate plus
  `allowPrivateNetworking` request field were added.

**Deliberately not taken**

- `4be512c0` (tamper-evident audit + OTLP): it replaces this fork's own
  `internal/handlers/dashboard/audit.go` and `adminAuditLog` wiring wholesale.
  Merging would have meant choosing between two audit implementations, which is
  a design decision rather than a port.
- `fb8edc46` (Claude Code prompt-cache stabilisation): it edits
  `internal/thinking/writers.go`, a package this tree does not have.

Verified: `go test ./...` (63 packages), the integration suite, the ported
upstream tests for each wave (`Weighted`, `MediaConnections`, `CustomJSON`,
`ImageEdits`, `OIDC`, `SAML`, `ProtectivePause`), `svelte-check` at the 69-error
baseline, `bun test src` at 657 tests, `go mod tidy` unchanged, and a
`CGO_ENABLED=0` cross-build for linux/darwin/windows.
