### Share quotas enforced, lab reasoning, and the two usage numbers the drawer was missing

**(a) Daily/monthly share budgets are enforced now.** The limiter gained windowed quota checks: a
key's `dailyQuota`/`monthlyQuota` columns (UTC day / calendar month, matched-form ledger sums
optionally read through the existing `TokenUsageReader` shape) are checked before dispatch right
after the lifetime quota, refused with a 403 that names the window, its spend, and the reset
moment (`X-Token-Quota-Window/Used/Limit/Reset`). Like the lifetime quota, windows never come from
the global fallback or a plan; a failed ledger read fails open, and a quota reader without window
support simply skips enforcement. The share-issue path writes the link's daily/monthly/one-time
limits onto the minted key, and the share-link editor gained the three limit inputs plus the
notes block (title/subtitle/body) rendered verbatim on the public page.

**(b) `resolveMs` + `reportedModel`** — the two numbers behind the reference latency bar's
`RESOLVE` tile and the "Reported by upstream" line:

- The logging middleware stamps each request's arrival into the context; the first forward attempt
  stamps the dispatch boundary (retries deliberately don't move it — gateway resolution happened
  once). Success and failure rows write `latency.resolve`, the latency summary adds
  `avgResolveMs`/`resolveSamples`, and the usage table's latency bar gained the Resolve tile —
  every tile now carries a tooltip quoting the metric's definition, the window, and its sample
  count.
- The forward lane captures the first `model` name an upstream response claims (stream chunks,
  JSON bodies) and failure rows pull it from the upstream error body. The requests table's
  provider/model cell shows `⚙ <reportedModel>` whenever the upstream's answer differs from the
  requested model — a silent model swap is now visible without opening the row.

Verified: new window-quota unit test (window spans, matched-form counting, column round trip,
limiter reader), `go build`, `go test ./internal/db/ ./internal/middleware/ ./internal/handlers/`
green, `bun run build`, `vet-svelte` at baseline 69, `bun test` 646 pass, oxlint clean,
dist 4.8 MB.
