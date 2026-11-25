### Ported: pricing sync, agy-acp warm pool, per-model circuit breaker, Antigravity identity

Second upstream wave, all serving the ACP multi-account + long-Claude setup:

- **Pricing sync**: `internal/pricing/tables.go` regenerated from upstream
  (`claude-fable-5-1/5-2`, `claude-haiku-5-5`, `claude-opus-5-5`,
  `gemini-4-hydrogen-medium`, `gpt-6.1-terra`, the whole `commandcode-goat`
  tariff block, and more). Cost rows stopped being silently zero. The fork's
  hand-added Mercury block (OpenRouter-sourced; no upstream row exists) is
  preserved — the only intentional divergence left in the file.
- **agy-acp trio** (`0edffef6` + `fe7cb280` + `3949f172`, files arrived with
  the recovery batch; `turn.go` completed here): warm worker pool per account
  (`AGY_ACP_POOL=0` restores spawn-per-turn), status-only stall re-prompt
  (up to 2 nudges, then `ErrStall`/502 so failover advances), queued ACP
  notifications drained before the prompt result completes, and client
  cancellation sends `session/cancel` while keeping healthy pooled workers.
- **#1419 per-model circuit breaker**: new `internal/modelbreaker` package,
  gate in `tryForwardWithConnection`, dashboard endpoints
  `/api/model-breakers[/reset|/{provider}/{model}/reset]`. Five model-scoped
  failures (verdict from `internal/errclass` scope classification) open a
  60s cooldown, doubling per cycle, capped at 10 minutes; three cycles
  disable the pair until an operator resets it. Provider-scoped 5xx and
  account-scoped 429 are deliberately NOT charged here — a briefly-down
  provider must not park every sibling model. Probes are exempt.
- **#1440 Antigravity identity**: `ensureAntigravityIdentity` prepends the
  official 2.33.0 "You are Antigravity Agent…" block to
  `systemInstruction.parts` (parity decolua/9router e37cb78e1) unless
  already present; the client's system prompt is preserved after it.
  Tests updated to the parts-shifted shape.

Verified: `go test ./...` 72 pkgs ok (+modelbreaker); `bun test web/src`
693 pass / 0 fail; `make vet-svelte` 0 unresolved, 69 errors (= baseline).
