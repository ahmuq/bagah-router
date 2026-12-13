### Upstream sync batch 6 — guardrails reversible masking, Claude signed thinking, Desearch, Azure pools

Engine-level fixes ported from `luqman-v1/9router-go` since `v1.9.19-exp.7` (no dashboard UI changes; the fork's Cartethyia reskin is untouched):

- **Guardrails reversible masking** (#2189 + #2201/#2279/#2199): `internal/guardrails/*` taken from upstream — detector hits are masked with stable tokens and restored in the streamed reply, so agentic tool rounds don't re-prompt on redacted values.
- **Claude signed thinking** (#2141, decolua/9router f62c8c04): taken `claude_thinking.go`, `claude_messages.go`, new `claude_thinking_store.go`; `RestoreClaudeStoredThinkingBody` spliced into `fallback_forward.go` after `EnsureClaudeMessagesFor`; `claude_blocks.go` now keeps thinking blocks whose signature this gateway issued (`isKnownClaudeSignatureAny`), not only format-valid ones. **Deferred**: the recovery safety-net retry in `proxy/executor/openai.go` (reject-restored-thinking → resend sans thinking) needs upstream's #2061 OnUpstreamError retry machinery, which this fork's ForwardOpenAI doesn't have yet.
- **additionalProperties on strict schemas** (#2132): tool-schema sanitizer now runs only when the response format forces it (`shouldSanitizeOpenAITools`); a provider-declared `additionalProperties: false` survives passthrough.
- **Drop thinking blocks from tool_calls turns** (#1863): `openai_filter_messages.go` taken from upstream.
- **Orphaned tool results** (#2193→bfe45768): `tool_pairing.go` taken — repair runs after pruning so a subagent-dispatched result still pairs.
- **Codex streaming failover** (`a83d2998`): new `codex_bootstrap.go` — a chunked 200 whose first frame is an error now fails over before any byte is committed; wired into `handleCodexStream`.
- **Desearch web search** (#2151): new provider lane (`internal/handlers/media/desearch_search.go`) + registry/catalog entries + `desearch.png` artwork; wired into both media forward paths and key validation.
- **Azure deployment pools** (#2297): `providers.GetAzureDeploymentPool` (new `azure_deployment.go`); `ForwardAzure` degrades to the single-connection base URL when the deployment only exists in a pool; `filterAzureDeploymentPools` narrows candidates per deployment; `/v1/models` publishes pooled names as model ids.

Deliberately **not** ported (restructure conflicts, engine fixes unaffected):

- **OpenCode CLI (ACP) lane** (#2186, `818b3c1b`): moves `internal/acp/agy/client.go` into `internal/acp/` and refactors transport — collides with this fork's seed-by-arguments MCP bridge fix (`e596f09d`). Port later as its own surgery.
- **Gemini native/STT/TTS 404 restructure** (`87fa411e`): splits `gemini_image.go` across three new files plus dispatch changes in `media.go`/`media_forward.go`, which carry fork deltas (cloudflare lane). Port later as its own surgery.

Verified: `go build ./...`, `go vet ./...`, `go test ./...` (74 packages ok), `go test -tags=integration ./internal/integration/` ok, `cd web && bun test src` (816 pass), `make vet-svelte` (baseline tightened 69 → 65), `bun run build` ok.
