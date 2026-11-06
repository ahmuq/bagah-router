### feat(usage): report a Success Rate beside request totals

Ports the metric half of upstream `#877` (the Hallucination / Stuck Loop
detector already lives in this fork and is untouched). `/api/usage/stats` now
carries `totalErrors` and `successRate`, the provider breakdown carries `errors`,
and `/api/usage/dashboard` adds an all-time `successRate` to the lifetime cards.
The Overview KPI row and the Details dashboard both render it: a dash when the
window recorded no request (no traffic is neither 0% nor 100%), and a
success/warning/danger tone at the 95%/80% bands.

The failure count describes the same window as the requests. Sub-day windows
fold the ledger's failed rows and take the larger of that and the detail ring's
`status = 'error'` count since the window's cutoff — a failure whose ledger
write was skipped still has a detail row, and summing the two sources would
count one failure twice. Whole-day windows read the daily rollup instead, so
`LogFailure` now adds its request and error there (provider and model buckets
only); cost and token totals stay at zero, because a failed call is not spend.
Out-of-window failures reach neither total, so a 1h window cannot inherit a
month's errors.

Frontend changes are adaptive: the fork's `StatCard`/`Card` components and
`bg-surface`/`text-text-main` tokens, not upstream markup.
