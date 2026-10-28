### Share model cards report the operator's declared context/output limits

A custom-provider model declared with **1M context / 384k output** rendered as **1M / 124k** on the
public share page. The frontend was faithful; the backend summary was wrong.

`shareModelInfo` asked the capability chain with an **empty provider**:
`providers.GetCapabilitiesDetailForModel("", target)`. Every operator declaration that chain merges
is provider-keyed — the dashboard's per-model limits override, custom-model rows
(`ContextWindow`/`MaxOutput` from the custom provider form), and provider token-limit tables. With
`""` they were all skipped and the catalog's 124k fallback won.

The function now derives the provider from the resolved alias target (the same rule chat's
`/v1/models` entries already use), so the share cards report the declared numbers. Covered for both
a direct model id and a public alias (`bansos/…`) pointing at it.

Verified: new `TestShareModelInfoUsesDeclaredLimits` (1M/384k for the id and through the alias),
full `go test ./...`, `golangci-lint v2.15.0 --new-from-rev` 0 issues.
