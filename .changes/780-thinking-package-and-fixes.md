### The thinking package, and the four fixes that were waiting on it

`internal/thinking` is ported whole — production and tests — from upstream. It
owns the reasoning wire dialect per model: which formats exist (`openai`,
`claude-adaptive`, `claude-budget`, `gemini-level`, `gemini-budget`, `zai`,
`qwen`, `kimi`, `deepseek`, `commandcode`, `minimax`, `hunyuan`, `step`), which
levels a model accepts, how a bare body is clamped to them, and how the resolved
intent is written back onto the request. Six upstream commits could not be taken
without it; four are now in.

Two things it needed from this fork's providers package:

- `CanDisableThinking` as an exported method over the tri-state flag the fork
  already carried, so the package can ask the question without re-deriving it.
- `ThinkingFormatFor`, which reads a provider-level dialect declared once per
  provider. This is the case that matters on an OpenAI-compatible gateway: its
  models have no capability row at all, so without the provider declaration the
  translator would answer "[not supported]" to a model that does accept the
  field. Thirteen registry entries declare one — `hcnsec` is omitted, that
  provider does not exist here.

Two capability rows the ported tests pin were missing and are added:
`muse-spark-1.3-contributor` (plus the flag saying thinking cannot be disabled on
its siblings), and the `gemini*omni*` pattern in both the capability and the
level tables. The omni row must sit above the numbered patterns: an omni id
carrying a series number (`gemini-4-omni-*`) is otherwise claimed by
`*gemini-4*` and advertises a `medium` the model rejects.

### The fixes

- **A Gemini turn keeps every tool result** (`#1164`). A parallel-tool turn
  carries several `functionResponse` parts in one content block; the conversion
  kept only the last and put it after the assistant message, leaving the other
  `tool_call` ids unanswered — which providers reject. Extracted into
  `convertGeminiClientContent` so the ordering rule lives in one place.
- **DeepSeek reasoning survives conversion** (`#1152`). DeepSeek 400s a
  multi-turn request whose assistant turns lack `reasoning_content` after a
  thinking turn, and a Gemini model turn's thought parts were dropped entirely.
  Thoughts now become `reasoning_content` (joined with a newline; an empty
  thought contributes nothing), and `reason_result` is accepted as a third
  reasoning spelling beside `reasoning_content` and `reasoning`.
- **Antigravity stops 429-ing a legitimate Claude Code session** (`#1234`). The
  upstream flags a turn from stock sentences Claude Code always sends — the
  dual-use security paragraph, the pasted-content notice. Those are stripped from
  the system instruction only, and the Claude Code identity in them rewritten,
  while caller content is untouched.
- **Token limits resolve through the catalog alias** (`#1250`). A model looked up
  by its short id missed the catalog row and fell back to a pattern default, so
  `oc/hy4` published 128k where the catalog declares 1M.
- **OpenCode reports the selected free model** (`#1224`) rather than a fixed one.

Two tests from the ported commits are not taken, because their premise does not
exist here: `TestReasoningContentPreservedOnAssistantTurns` drives upstream's
`FilterToOpenAIFormat` pass, and `TestStripCompetitivePrompts_
CanonicalizesOMPHarnessMarkersInSystemOnly` pins a canonical guideline
substitution this fork has no text for. The ported `marshal_stable_test.go` is
upstream's rewrite plus the fork's two prefix-stability tests, which upstream
dropped in that rewrite but the property still holds.

Not ported: `#1246` (opencode paid-zen auth, title bypass, first-event failover)
needs `maxOpencodeStealthClients` and the zen-lane cache-key refactor, a chain of
its own.

Verified: `go test ./...`, `go test ./internal/integration -tags=integration`,
`CGO_ENABLED=0` build for every `CROSS_TARGETS` pair, `bun test src`,
`bun run ratchet:svelte`, `bun run build`, `make build`.
