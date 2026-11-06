### feat(combos): combo-to-combo fallback chain and nested combo expansion

A combo could only list concrete `provider/model` leaves. When every one of its
members failed on a retryable error the turn ended, even if the operator had a
second combo that could serve it. Upstream `decolua/9router` #5307 (PR #807)
adds a fallback chain between combos; this port brings that semantic to the Go
gateway without disturbing the fork's own combo features (fusion, seat identity,
model mapping, smart/round-robin/sticky ordering).

`ComboStrategy` gains `FallbackCombos []string`. It is read from
`comboStrategies.<name>.fallbackCombos` by `GetSettings` and written back by
`SetComboStrategy`; a `fallback` row that carries a chain is now real
configuration, so the "a bare fallback row is the default, drop it" cleanup no
longer deletes it. Rows without the key are byte-for-byte unchanged.

When every member of a combo fails, both combo loops (`/v1/chat/completions`
and `/v1/messages`) consult the chain, in stored order, and retry the same
request against each secondary combo's flattened members. Two rules bound it:

- A non-retryable 4xx (anything but 429) halts immediately. The request itself
  is wrong, so replaying it against another combo would only multiply the same
  rejection. 429 and 5xx still walk the chain.
- A combo already on the current path is skipped, so `A -> B -> A` ends instead
  of recursing. Each child receives its own copy of the visited set, which is
  what lets a multi-hop chain continue past an intermediate combo that failed
  (`A -> [B, C]` with `B` failing still reaches `C`). A child combo that fails
  returns without writing its terminal error, leaving the shared response
  writer uncommitted for the parent's next link.

Nested expansion (`flattenComboModels`) now goes through `expandComboModels`,
which keeps the existing cycle guard (`visiting`) and adds upstream's depth cap
of 5. A bare member that is neither a combo nor an alias is skipped rather than
forwarded as a name no provider can resolve; a combo referencing itself still
recovers gracefully when it also names a real leaf.

The upstream `combo_fallback_chain_test.go` is ported with two adaptations:
its `x-9router-combo` header assertions are dropped because this fork does not
publish route metadata headers, and retryable-failure mocks answer 500 instead
of 503 because the transport's 503 retry policy spends ~6s of backoff per
failure (503 remains covered by the chain's own status check). Added coverage
for the messages lane, for chain-cycle termination at the resolver, for the
depth boundary (five nested combos resolve, six stop), and for the settings
round trip including invalid `fallbackCombos` entries.

Verified with `go test ./internal/handlers/chat/ ./internal/db/ -count=1`.
