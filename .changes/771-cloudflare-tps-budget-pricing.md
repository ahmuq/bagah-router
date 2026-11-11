### Upstream sync: cloudflare-ai content, smart-rule recovery, model speed, key budget read

- **cloudflare-ai flattens array content before the wire** (upstream `06d71176`,
  #1095). Workers AI answers `400 AiError … Type mismatch of
  '/messages/0/content', 'array' not in 'string'` for OpenAI-style content
  blocks. The fork has no `translator/openai_filter` layer to hang upstream's
  `FilterOptions.FlattenContent` on, so the rule lives where the fork's provider
  rules already live: a dedicated executor (`ForwardCloudflareAI`) that rewrites
  the body and then calls `ForwardOpenAI`. Text blocks concatenate in order,
  other block kinds contribute nothing, and a body with no array content is
  forwarded byte-for-byte.
- **Smart-combo rules stored double-encoded are readable again** (upstream
  `06d71176`). `ParseRules` unquotes a JSON-string-of-JSON recursively (bounded
  at 3 levels) instead of failing every dashboard load with "stored rules
  unreadable"; the final error text is unchanged.
- **Usage breakdown shows generation speed per model** (upstream `f9ed4f4b`,
  #1022). `GetModelTPSSince` folds `requestDetails` into a tokens-per-second
  rate — measured over `total − ttft` when both are known, because the wait
  before the first token is queueing rather than generation, with a fallback to
  the full latency for sub-50 ms slices and a 300 tok/s sanity ceiling. The
  stats response carries `avgTps` per model, and the breakdown's Model view
  prints `N tok/s` next to the token count. Zero-duration and failed rows
  contribute nothing, so a window without timed rows hides the figure instead
  of claiming zero throughput.
- **`GET /api/keys/{id}/budget`** (upstream `c2d5bae9`, #1041). Reports the
  resolved budget (plan first, then the key's own columns), the spend measured
  by the same ledger statement the limiter runs per request, the remaining
  headroom on both axes, the window's reset instant, and an `ok` / `warning` /
  `exhausted` status. Unlike the request path, a failed spend read is a 500
  rather than a zero: a dashboard read that silently said "fresh key" about an
  exhausted one would be worse than an error. A hashed key row reports that its
  spend cannot be attributed instead of inventing a number. The key policy modal
  renders the readout, so the figure is visible without a second tool.
- **Pricing table resynced from upstream** (371 → 449 lines): the provider
  override blocks for `commandcode`, `cmc`, `tokenrouter`, `br`, `brx`, `nous`,
  the Mistral catalogue rows, and the newer Claude entries. The hand-added
  Inception Mercury rows stay, with their comment naming OpenRouter as the only
  published price list.

Verified: full `go test ./...` green, the integration suite green — including a
new test that proves `GET /api/keys/{id}/budget` answers 200 through the
production router rather than only through the handler — plus a live smoke on
the rebuilt gateway (`200` with a real key, `404` for an unknown one). The
embedded-asset tests were rerun after the frontend build, since a build writing
`dist/` while `go test ./...` compiles captures a half-finished bundle.
