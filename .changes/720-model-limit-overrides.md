### Per-model context and output ceilings are editable

Every model row on the provider page now has an edit control next to
`1.0M ctx · 128k out`. The catalog's numbers are a guess for any provider that
does not publish its limits, and until now correcting one meant editing a table
and rebuilding the binary — wrong in both directions, since too high accepts
prompts the upstream refuses and too low budgets a 1M model as 128k.

- **Operator override, not a shadow catalog.** `PUT /api/models/limits` stores
  `{provider, model, contextWindow, maxOutput}` in the `modelLimits` kv scope and
  publishes it through `providers.SetModelLimitsOverride`. It outranks every
  catalog source — including a custom model row's own declaration, which is what
  the static-catalog refusal in `SetCustomModelCaps` exists to protect: the row
  stays the row, and clearing the override restores whatever the chain below
  says.
- **Applies where it matters.** The override is applied in
  `GetCapabilitiesForModel` (the cached block dispatch reads) and seeded at level
  0 of `GetCapabilitiesDetailForModel`, so `/v1/models`, the dashboard and
  routing all agree. A zero on one field leaves that field to the catalog; both
  zero clears the override.
- **Survives a restart.** `LoadModelLimits` republishes the stored rows at boot
  (`fx.Invoke` in the database module). Verification on a live gateway: save
  200000/32000 → row and `/v1/models` change → `9router-go stop && start` →
  still 200000/32000 → clear → back to the catalog's 1.0M/128k.
- **Alias-aware.** A save under the dashboard's storage prefix (`cc`) is stored
  under the canonical id (`claude`) as well, because the caps route resolves the
  alias before it reads while a dispatch may see either.
- **Validation and feedback.** Output larger than the context window, negative
  numbers, or an empty provider/model are refused with 400. The caps response
  gains `limitsOverridden`, which is what makes the row's icon change and the
  dialog's "clear both to remove the override" sentence true.

Verification: `go test ./internal/providers/ ./internal/handlers/dashboard/`
(new precedence, alias and endpoint cases), `go test ./...` green, `bun test
./src` (633 pass), `make vet-svelte` (77 = baseline), `bun run build`, and a
Playwright pass that edits `cc/claude-opus-5-5` to 200k/32k, reloads, restarts
the gateway, and resets it back to 1.0M/128k.
