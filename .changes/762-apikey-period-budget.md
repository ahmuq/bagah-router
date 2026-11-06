### feat(budget): enforce a per-period spend ceiling on API keys

Ports the F-2 budget engine from upstream #848. The plans table and the
`apiKeys` columns have carried `limitMicros`, `limitTokens`, `budgetPeriod`,
`alertPct` and `hardCutoff` since F-3, and `policy.Resolve` has merged them
since the same release, but nothing read them: a key could be given a monthly
ceiling and spend without limit. This change is the reader.

**The engine.** `internal/budget` resolves a period onto a timestamp floor
(daily starts at local midnight, weekly on Monday, monthly on the first, total
unbounded) and measures one key's consumption from the usage ledger. Cost is
converted to integer micros exactly once, in SQL, so no float reaches the
comparison that refuses a request. An unknown or empty period resolves to
monthly rather than to unbounded: a typo in a plan must not silently disable the
ceiling it was written for.

**The enforcement.** The limiter checks the budget after the lifetime token
quota and the windowed token quotas, and before TPM, so an over-budget request
is answered `402` with `X-Budget-Limit` / `X-Budget-Spent` instead of a
token-bucket `429` that would send the client looking at the wrong limit. A
`Retry-After` names the period reset, and a `total` budget omits it because
waiting never helps there. A soft ceiling (`hardCutoff` off) serves the request
with `X-Budget-Status: approaching` once the spend reaches the configured alert
percentage, so a client can see the budget closing without being cut off
mid-session. A key with no budget armed costs no ledger read at all, and a
failed read fails open — a spend ceiling is not an access grant.

**The dashboard.** `GET /api/keys` publishes the five budget axes, `PUT
/api/keys/{id}` accepts them with the same merge rule the rate limits use (an
omitted field keeps the stored value, an explicit zero clears the axis), rejects
a negative limit and a period outside `daily|weekly|monthly|total` before the
first write, and the database backup export/import carries the columns so a
restore cannot silently clear a ceiling.

**The schema.** Five additive `apiKeys` columns, backfilled on the next
bootstrap, so an existing install upgrades in place. Every budget column
defaults to 0/`""`, which is the "not set" reading that leaves the key's plan —
or no budget — in charge.

Verified: `go build ./internal/...`; `go test ./internal/budget
./internal/db ./internal/middleware ./internal/policy
./internal/handlers/dashboard`; `go test ./internal/integration
-tags=integration -run Budget` — five end-to-end cases, including an exhausted
key refused 402 without reaching the upstream and a monthly window excluding
spend from a previous month.

Refs upstream #848 (budget slice).
