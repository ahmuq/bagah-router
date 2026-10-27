### Fixes: the traffic chart's hourly buckets and the status-code chips

Two real bugs found while exercising the usage page after the metric work.

**Hourly traffic was empty ("No usage recorded in this period").** The `requests`/`cached` chart
columns change had read `cachedTokens` off `usageHistory`, which has no such column — cached tokens
live inside the `tokens` JSON. The SQL failed, the chart swallowed the error and returned empty
buckets, so 1h/6h/24h plotted zero while the stats cards reported traffic. The query now derives
the value with `json_extract(tokens, '$.cached_tokens')`; hourly, 6h, 24h and daily paths all
report rows again (live check: 1h → 9 requests / 1983 tokens, matching the stats card).

**Status chips did not filter.** `HandleRequestDetails` normalised any status that was not
`ok`/`error` to the empty string, so a numeric chip (403, 502, …) requested the unfiltered page and
200 rows stayed visible. Numeric codes now pass through to the SQL filter, and the filter's
buckets were aligned with the chip counts (`StatusCounts`):

- a code chip matches `json_extract(data,'$.httpStatus')` exactly;
- the `error` chip is the **legacy no-code bucket** — coded failures belong to their code;
- the `200` chip also owns pre-code success rows, because `StatusCounts` counts them under 200.

Verified: new DB tests (403/502/200 exact matches including the pre-code row, error = legacy only),
full `go test ./...`, `golangci-lint v2.15.0 --new-from-rev` 0 issues; live check — 403 → 7 rows all
403, 502 → 3, 200 → 16, error → 16 no-code rows, no cross-contamination.
