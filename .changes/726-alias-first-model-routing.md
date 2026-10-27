### Alias-first model routing (share-page Test fix)

The share page's model Test called `/v1/chat/completions` with `bansos/DeepSeek-V4.1-Flash-1017`
and failed: `resolveModel` treated any string containing `/` as `provider/model` **before** asking
the alias table, so the public prefix became a provider name that does not exist. The alias had
been registered correctly all along.

- `resolveModel` now resolves an exact model alias on the whole requested string **before** the
  provider/model split, mirroring the reference (`resolveAliasTarget` → `resolveAlias`, which runs
  alias-first with chain following).
- Alias chains are followed to their final target (max 16 hops). A cycle is refused with an
  explicit `routing alias cycle at …` error instead of resolving to one of its own members — a
  provider that cannot exist is worse than a clear failure.
- `/v1/models` for a key with an allowlist now includes the exact alias names that allowlist
  permits (with capabilities/limits resolved from the alias target). Every SDK and CLI lists models
  on startup; a listing that omitted `bansos/…` sent recipients hunting for a model the gateway
  would actually accept. Wildcards deliberately do not enumerate aliases — a pattern is not an
  invitation to publish every name it matches.

Verified: new `TestResolveModelAliasFirst` (slashed alias, chained alias, cycle termination error),
full `go test ./...`, full integration suite, `golangci-lint v2.15.0 --new-from-rev` 0 issues.
