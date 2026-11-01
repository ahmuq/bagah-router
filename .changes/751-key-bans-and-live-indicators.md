### API-key bans, and two live indicators

**Bans.** `POST /api/keys/{id}/ban` marks a key banned with a reason and,
optionally, a deadline (1h / 6h / 12h / 1d / 7d, or permanent). It is
deliberately neither of the two things it sat between: *disable* flips
`isActive` — the operator's own switch, reversible with no record of why — and
*revoke* deletes the row and its usage history. A ban keeps the row, records
why, and refuses at the door; a temporary one lapses on its own without SQL,
and a stale `bannedUntil` in the past is not a ban at all.

- `apiKeys.banReason` / `apiKeys.bannedUntil` (additive columns), enforced in
  `middleware.RequireApiKey` after the key resolves so a banned caller learns
  the key is real but blocked. A ban meeting an expired contract reports the
  ban, because that is the fact the operator acted on.
- A ban change invalidates the auth cache by row id, so it takes effect now
  rather than when the cached verification's few-second TTL runs out.
- Every ban/unban writes an admin audit row naming the reason, so unbanning
  does not erase the history the cleared columns would have lost.
- UI: "Ban key…" in the row menu opens a reason + duration dialog (the duration
  list mirrors what the route accepts, so no offered choice can 400), a banned
  row carries a `banned` chip with the reason and deadline, and a **Banned**
  button in the header lists every ban in force with a per-row Unban.

**Live in-flight gauge on Overview.** The number was polled every five seconds,
so a burst that finished in two never appeared. It now reads the gateway's own
`/api/usage/stream` (SSE), which pushes `pending.count` and the distinct client
count whenever the tracker changes; the card says `· live` while the feed is up
and falls back to the ring length when it is not. The slower poll stays for the
figures that change on a scale a stream would only add traffic for (30s).

**Live proxy-pool traffic.** A pool's in-flight number is the sum of its bound
connections', joined from `pending.byAccount` — no new endpoint, no new
tracking. `web/src/lib/poolInFlight.ts` holds the join and is unit-tested,
including the two places a binding lives (the connection's own `proxyPoolId`,
and `providerStrategies[provider].proxyPoolId`) and the alias direction that a
test caught: a setting stored under `opencode` must be found from a connection
spelled `oc`. Cards show `N in flight` while carrying traffic and `idle` when
the feed is live but nothing is moving.

Not ported from the reference: per-pool byte accounting and pool-health push
events (the gateway tracks neither today), so "live" here means in-flight
traffic plus the probe status the page already loads.

Verified: `go test ./...` green, the integration suite green, `bun test src` 645
pass (new: ban predicate table, ban lifecycle through the router, pool
in-flight join), `bunx oxlint` clean, `make vet-svelte` 69 = baseline, and a
browser pass — `curl` before/after a ban goes 200 → 401 → 200 after unban, the
Banned dialog lists the key with its reason and lapse time, Overview reads
`IN FLIGHT 0 · Nothing in flight · live`, and the pool cards show `idle`.
