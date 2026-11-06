### Mercury 3 (and the rest of the Inception family) is priced

`mercury-3` cost nothing in the ledger because no table row existed: neither
`decolua/9router` nor its Go port carries an Inception lane, so there was no
upstream row to regenerate from. Added from OpenRouter's public catalog, which
is the only published price list — `mercury-3` $0.10/$0.35 per 1M with cache
reads at $0.01, plus `mercury-2.5` ($0.04/$0.15) and `mercury-2`
($0.25/$0.75) so a family member never falls through to zero either.

Both spellings resolve: `GetPricingForModel` strips the vendor prefix, so a
custom node publishing `inception/mercury-3` is priced by the bare `mercury-3`
row. Reasoning and cache-creation rates are unpublished and stay zero, the same
convention `agnes-3.0-pro` uses; `CalculateCost` then falls back to the output
and input rate respectively, which is what the vendor charges.

The table is also behind upstream elsewhere — the Go port's `tables.go` is 414
lines against 362 here, the difference being provider override blocks
(`commandcode`, `cmc`, `tokenrouter`, `br`, `brx`, `nous`) and newer Claude
rows. Those are a separate sync.

Verified: `go test ./internal/pricing/` green, including a new table test for
the three ids and their vendor-qualified spelling, and a cost check that 1M in
+ 1M out on `mercury-3` lands at $0.45.
