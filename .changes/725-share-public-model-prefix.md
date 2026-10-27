### Public model names for share links (provider stays private), and the link policy fields that never persisted

**Public prefix on share links.** A share link can now carry a public alias namespace
(`modelPrefix`). When set — e.g. `bansos` — every granted model is registered as an alias
`<prefix>/<last-segment>` (`bansos/DeepSeek-V4.1-Flash-1017` for
`ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017`), the link stores and serves only those alias
names, and the public page therefore never shows the provider path. Recipients copy a name that
actually works: chat's existing alias resolution maps it back to the real model, and the link's
allowlist carries the same spelling, so model-access checks pass before resolution.

- Alias creation is idempotent for the same target and **409s on a collision** with a different
  model — silently repointing someone else's alias would redirect their traffic. Two selected
  models that share a short name under one prefix are refused with the pair named.
- `modelInfo` resolves an alias to its target first, so the model cards keep real context/output
  limits instead of `n/a`.
- The share-link editor gained a "Public prefix" input; blank keeps the previous behaviour (real
  names shown).

**Link policy fields were never stored.** The window limits and notes added earlier were parsed
from the create payload but the `shareLink` literal omitted them, so daily/monthly/lifetime budgets
and the notes text never reached the stored link — the public quota bars would read zero and notes
never render. The literal now carries `dailyLimit`, `monthlyLimit`, `oneTimeLimit`, `notes` and
`modelPrefix`, so a link created from the dashboard stores the policy it showed.

Verified: new share-link test (aliased public models, alias target readable, idempotent recreate,
409 on collision), `go test ./...` green, `golangci-lint v2.15.0 --new-from-rev` 0 issues,
`bun run build`, `vet-svelte` 69/69, `bun test` 646, oxlint clean.
