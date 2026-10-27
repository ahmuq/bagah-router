### Per-model context and output limits in the provider model list

Every model row on Providers → *provider* now states the two numbers a model is
actually chosen on, in the reference console's spelling:

```
cc/claude-opus-5-5
Claude Opus 5.5 · 1.0M ctx · 128k out
```

- **Source of truth is the catalog the gateway already serves.** The row reads
  `caps.contextWindow` / `caps.maxOutput` from `GET /api/models/caps?provider=…`
  — the same merge that already feeds the vision/reasoning icons and the combo
  capacity adapter — so a custom model's limits (set in Add Custom Model) and the
  static registry's numbers appear without a second lookup.
- **`n/a ctx` / `n/a out` when nothing is declared**, with a tooltip saying so,
  instead of a fabricated `0` or a blank gap. The gateway still enforces whatever
  the upstream reports at dispatch time; the label describes the catalog, and the
  tooltip says that.
- **`fmtModelTokens`** (`web/src/lib/compactNumber.ts`) formats a declared ceiling
  the way a catalog quotes it — `1.0M`, `128k`, `8192` — and deliberately ignores
  the usage-abbreviation toggle: a spec is not a measurement, so switching
  compact units off must not widen every row to `128,000 ctx`. `fmtTokens` is
  unchanged for usage figures.

Verification: `bun test ./src` (633 pass, including three new `fmtModelTokens`
cases), `make vet-svelte` (77 errors = baseline), `bun run build`, `make build`,
and a Playwright pass against the running gateway: Claude rows read
`1.0M ctx · 128k out` / `200k ctx · 64k out` at 1440 px, and the same pair wraps
under the model id at 390 px without clipping.
