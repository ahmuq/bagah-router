### The OpenAI format filter, and the two behaviours it unblocks

`translator.FilterToOpenAIFormat` is ported, with `StripContentTypes`:
it drops block signatures and — unless the provider is registered as keeping
them — `cache_control` markers, validates content block types, normalises tools
and `tool_choice`, and can flatten array content into a single string for a
validator that only accepts one. An empty message list comes back as
`ErrNoMessages` so the caller fails it locally instead of spending a call the
upstream would answer with a 400. A body the filter does not change is returned
byte for byte, so a plain request pays no re-serialisation.

It runs on the outbound path, which lands two upstream fixes:

- **Cloudflare AI Workers no longer reject array content.** Their validator
  answers `Type mismatch of '/messages/0/content', 'array' not in 'string'`
  (code 5006); that lane now gets the flatten.
- **A Cloudflare model that does not declare tool support gets prose, not a
  400.** The gateway's default capability is `Tools: true` for unknown models,
  so `providers.ExplicitToolSupport` asks the static registry directly: only an
  explicit declaration keeps the tool definitions and turns, everything else
  goes through the flattening combo fusion already uses — the retrieved context
  survives, without advertising a tool the model cannot call.

One thing the first attempt got wrong and the tests caught: the guard cannot be
the endpoint flags alone. A Messages client reaches that path with `claudeNative`
and `upstreamClaude` both unset, and the filter then rewrote a Claude tool into
`{type:"function"}`, which is precisely what a Claude upstream rejects — a
passing test (`TestHandleMessages_RequireClaudeToolType`) went red. The guard now
reads the body: a Claude tool declares `input_schema` where OpenAI declares
`parameters`.

The determinism suite that shipped with the filter is left out: it pins
deterministic serialisation across every translator, which is a separate change
this fork has not taken.

Not wired, and therefore not kept: `prepareInboundThinking` and the operator
`providerThinking` setting. The inbound half captures a reasoning intent that
only the outbound half consumes, so landing one without the other is dead code
that would also change the wire body without a consumer. Together they are the
next unit — the same hub that unblocks `#1095`, the Gemini thought-summary and
the reasoning-alias fixes.

Verified: `go test ./...`, `go test ./internal/integration -tags=integration`,
`bun test src`, `bun run ratchet:svelte`, `bun run build`.
