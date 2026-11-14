### Upstream fixes: streaming identity, DSML tool calls, parallel Codex tools

Five upstream fixes, merged rather than transliterated. Each was re-applied to
the fork's own architecture where upstream had moved code the fork still carries
in its older shape, and the pieces that depend on subsystems absent here were
left out and named below.

- **Streaming requests pin `Accept-Encoding: identity`** (`#1043`). Go's
  transport advertises gzip by default, and an edge that honours it with a
  buffered compressor releases a whole SSE turn at once instead of token by
  token — the "terputus-putus" a client sees. Streaming lanes now ask for
  identity, an operator `StaticHeader` still wins, and a non-compliant upstream
  that answers identity with gzip is unwrapped in `UnwrapIdentityGzip` so the
  caller never sees compressed bytes. Applied to the shared `newJSONRequest`,
  OpenAI, Gemini and the Azure/CommandCode lanes. The Vertex lane is absent from
  this fork, so its hunk was dropped.
- **DeepSeek DSML text becomes `tool_calls`** (`#1108`). A DeepSeek-family
  upstream can answer with its tool invocations as DSML markup inside the
  content field instead of structured `tool_calls`; agents then see prose and
  never run the tool. `ExtractDSMLToolCalls` parses every invoke in all marker
  spellings (ASCII or full-width bar, padded, with or without a slash on the
  closing tag), builds JSON arguments, and returns the surrounding prose with
  the markup stripped. Wired into both the non-streaming and streaming Claude
  translations, with a split-tag probe held across chunk boundaries so a `<` at
  the end of one chunk never leaks as text. The terminal assertions in the ported
  tests were re-pointed at the finish chunk: this fork emits the terminal pair
  there rather than deferring it until a usage chunk arrives.
- **Parallel Codex tool calls survive the classic Responses API** (`#1070`). The
  Chat→Responses transform dropped `parallel_tool_calls`, so every Codex turn
  serialised its tool calls. The flag is now forwarded verbatim, the body shaper
  decides the Lite wire shape and the header that announces it together instead
  of two places disagreeing, and the transform encodes deterministically.
  Upstream deleted two tests along with the code they pinned (the body-only Lite
  probe and its golden); behaviour is covered by the new classic-tools,
  interleaved-arguments and parallel-tools integration tests, which run through
  the production router.
- **A combo never resends an entry to a connection that already failed**
  (`#774`). The failed connection was only excluded within a single attempt, so
  every combo member retried the same exhausted accounts. Failures are now
  recorded per request and folded into the exclusion set. Two upstream helpers
  are left out because this fork has neither: the candidate-scoped context and
  the attempt recorder.
- **Custom models keep their real service kind** (`#1103`-family) and **a music
  model is no longer filed as video**. A custom model was stored as `llm`
  whatever it was, so an image or audio model added to a compatible node never
  reached its own media picker; the kind is inferred from the id when the
  operator does not state it. Both live in `web/src/lib/modelKindInference.ts`
  with unit tests.

Deliberately not ported, with the reason:

- `#827` and the thinking-normalisation commit need `internal/thinking`, a
  package this fork does not have.
- `#777` needs the combo response-timeout gate (`comboResponseTimeout`), which
  is a feature of its own here.
- `#1102` overlaps the prompt-cache parsing this fork already gained from
  `#1121`; its remaining edits sit in the same functions and would fight that
  work rather than extend it.

Verified: `go test ./...`, `go test ./internal/integration -tags=integration`,
`bun test src` (681 pass), `bun run ratchet:svelte` (69 = baseline),
`bun run build`, `make build`.
