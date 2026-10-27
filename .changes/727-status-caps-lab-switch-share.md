### HTTP status ledger, capability editing, streaming lab, invoke switch, handoff links

- **The ledger records the HTTP code, the delivery mode and the kept payload
  stages.** Success and failure paths both write `httpStatus`, `stream` and a
  capture bitset (request / response / tokens) into `usageHistory.meta` and the
  request detail payload. **Failed requests now create a ledger row** (tokens
  0, cost 0, status `error`): before this the ledger only ever saw successes, so
  the dashboard's error chips and request total described a gateway that never
  failed. Status chips are grouped by code (`200`, `429`, …) with the older
  vocabulary falling back to `200`/`error`; the request filter accepts a numeric
  code and the list shows the code, streaming label and capture icons.
- **Model capability overrides.** `PUT /api/models/limits` now also stores
  vision / search / reasoning / jailbreak / tools as explicit flags (pointers, so
  clearing a window does not clear a capability), applied in
  `GetCapabilitiesForModel`. The model dialog edits limits and flags together.
- **Key creation sets expiry, token budget and plan** in the same form as RPM /
  TPM / concurrency / model allowlist.
- **Global invoke switch.** `GET/PUT /api/gateway/switch` stores one flag;
  `middleware.RequireGatewayActive` answers 503 `gateway_paused` for every `/v1`
  request while it is on (cached for a second, never touching keys or combos).
  The Overview card toggles it.
- **Model Lab is a streaming chat**: SSE deltas render token by token, TTFT /
  total / tok-s are measured, multi-turn history is sent with each turn, and
  conversations persist in a bounded localStorage list (new/select/delete,
  stop button, abort). Verified against an intercepted SSE upstream so no
  provider quota is spent.
- **Share links gained a second kind and recipient-visible data.** `handoff`
  reveals one existing key; `enroll` mints keys that inherit the link's policy.
  The public page lists granted models with `ctx · out` resolved from the
  capability chain, and shows the recipient's own usage totals (requests,
  tokens, keys issued) from a link-scoped stats endpoint.

Verification: `go test ./...` green (new tests: status grouping by code,
capability-flag override, handoff reveal and refusal to issue, gateway switch
round trip), `bun test src scripts` 630 pass, `bunx oxlint --deny-warnings`
clean, `make vet-svelte` 74, `make build`, and a Playwright pass: chips
`All 1 / 200 1`, capability save visible in `/api/models/caps`, `/v1` 503 while
paused and back afterwards, handoff page revealing the key, enrollment page
showing `claude-opus-5-5 · 1.0M ctx · 128k out`, and a streamed `Hello` with
`TTFT 20ms · 95.2 tok/s` in the lab.

Still open from the reference: daily/monthly token budgets on share policies
(only the one-time line is enforced through the key budget), image/media tools in
the lab, and per-link family statistics across recipients.
