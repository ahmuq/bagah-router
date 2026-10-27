### Audit round: privilege boundary, capture correctness, share numbers

Two independent audits (backend and frontend) over the whole session range. Everything below is
fixed and covered; the deliberately deferred items are listed at the end.

**Privilege boundary (blocker).** The dashboard gate admitted *any* active API key. A share link
hands a key to an untrusted party, so that recipient could rewrite its own limits, mint
unrestricted keys, rotate someone else's secret and read every link's handoff token. Share keys
(`machineId="share"` or any `shareLinkCode`) are now refused by `RequireDashboardAuth` outright;
admitted key callers are stamped into the context so audit and ownership can name them.

**Captured payloads (blockers).** Payload read/download routes are dashboard-only (the engine
group copies are gone), and every key-authenticated read must own the row: the detail's
`clientKey` must equal the caller's ledger mask. Download no longer disguises storage/database
faults as a successful download of a different artifact (410 for unreadable frames, 500 for DB
errors, fallback only when the reference row is absent).

**Capture pipeline (blockers).**
- Streaming frames could never persist: SSE text is not JSON, `json.Marshal` refused the
  `RawMessage`, and the write failed silently. Non-JSON bodies are stored as JSON strings.
- Metadata mode leaked the model's answer through the client fallback; the fallback is now
  full-mode only.
- `ResetStages` set the response buffers to nil and never re-armed them, so every provider
  response after the first forward attempt (including the successful one) was dropped. All stages
  are recreated per attempt; the in-attempt 401 retry resets too.
- Shutdown drains the accepted backlog instead of dropping it; a same-hour restart seeds the file
  offset from disk; pruning skips the file the writer holds open; stage buffers share the depth
  budget instead of each holding the full amount.

**Share numbers and policy.**
- Public stats were a guaranteed 500 (`clientIp` column does not exist — it lives in `meta`) and
  would have been zero anyway (`keikey.Mask` vs the writer's `handlerutil.MaskAPIKey`). Fixed, with
  UTC windows (the bars now share the limiter's clock), lifetime totals over the whole ledger (the
  bar compares the key's real budget), handoff links counting their own key, `rows.Err` checked,
  and recipient addresses truncated to /24 or prefix before leaving the gateway.
- Link edits are presence-aware: `{"label":"x"}` no longer wipes models, allowlists and limits.
  Omitted fields stay untouched; negatives are rejected; expiry is clamped like create; edits
  propagate rate limits, windowed budgets, lifetime budget and expiry to already-issued keys and
  invalidate their auth cache.
- Revoke deactivates the family first (so a failed deactivation leaves the link active and says
  so), invalidates each key's auth cache, then records `revokedAt`. Purge removes the aliases the
  link created when no other link depends on them.
- Model prefixes may no longer shadow a provider id, provider alias or provider-node prefix (the
  cross-provider hijack the repo forbids); aliases are tracked on the link and chain-resolved for
  the model cards. Create dedupes models; handoff stores the trimmed key id; handoff pages report
  the revealed key's own limits and allowlist; issue reads a bounded body, truncates names on rune
  boundaries, refuses an unparseable expiry (fail closed) and deletes a half-configured key instead
  of leaving an active orphan.

**Usage surfaces.** `/api/keys` now carries the provenance columns (the "shared · …" line was
dead). Chart cached tokens are read through `json_valid` (a malformed row no longer flattens the
whole chart to zero). The requests list carries `payload.stages`, so the four stage icons render
the real capture bits instead of mislabelling the legacy token bit. Audit action filters are prefix
matches (`api_key.` now works). Alias chains fail closed on unreadable tables and on >16 hops.
Window-cache snapshots copy `byClient`/`byClientIp` and aging subtracts them (previously dead and
growing). The frontend no longer crashes on duplicate models or on a backend "other" family
colliding with its own tail fold; a failed stats read renders "usage unavailable" instead of zero;
a transient load error no longer deletes the recipient's only saved key; SSE EOF now greys the live
pill and reconnects; the payload drawer's stale failure cannot blank a newer row.

Verified: new tests for the stats endpoint (real totals + masked IP), handoff key policy, update
propagation, create dedupe, streaming frame persistence, metadata mode with a client body, the
status-code filter buckets, windowed quota enforcement, window quota round trip, audit prefix and
actor filters; full `go test ./...`, `go test -tags=integration ./internal/integration/...`,
`golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte` 69/69,
`bun test` 646, oxlint clean; live: public stats answers 2 requests / 428 tokens / 1 masked IP.

Deferred (audit items accepted as known debt, not fixed here): provider/IP masks still leak through
alt text and tooltips while masking is on; capture prune still reads whole files; the daily rollup
still counts successes only (chart/table periods disagree on "requests"); the request search is
page-local; several empty-state copy and a11y nits from the frontend audit.
