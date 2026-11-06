### Upstream batch 2: provider-lane fixes and one new lane

Merged forward the provider commits that compose with this fork's lanes.

- **Cloudflare-AI**: image parts survive for vision models (they were dropped in
  translation), FLUX.1 Schnell no longer receives `width`/`height` it rejects,
  and `{accountId}` in the base URL resolves from the connection's own data
  instead of `CLOUDFLARE_ACCOUNT_ID` read at package init.
- **Gemini**: `/v1beta` keeps `tools` and `functionCall`/`functionResponse`
  blocks for Gemini clients, `cleanGeminiSchema` normalizes integer constraints
  and enums, and header timeouts classify as a retryable 502 so failover
  happens, not a dead request. Tiered `gemini-3.6/3.7/3.8` ids clamp
  `minimal` to `low` — the upstream answers 400 for MINIMAL on those families.
- **Embeddings**: OpenAI `dimensions` forwards to Gemini
  `outputDimensionality`.
- **MiniMax**: `output_config` is stripped for the Claude-compatible endpoint
  (400 "invalid params"), and `X-Mavis-Agent-Id` defaults to `main`.
- **CommandCode**: multi-turn chats get the `reasoning_content` placeholder the
  upstream expects, non-stream responses fold to JSON instead of leaking NDJSON,
  and the 200000 `max_tokens` cap is advertised and enforced.
- **CodeBuddy**: `ck_` WorkBuddy keys authenticate through the headers WorkBuddy
  sends, and the CN lane replicates the official device identity/telemetry that
  kept accounts from being flagged. Plan-restriction codes (`11158`,
  `model_not_in_plan`) classify as long cooldowns.
- **Cursor**: Composer visible output is decoded after the last thinking tag.
- **OpenCode** free tier aliases declared tool names containing "terminal".
- **Freebuff** sends `x-freebuff-sse-gzip-recovery` on chat completions.
- **Volcengine Ark** folds a GLM-5 output budget above Ark's 4096 ceiling.
- **Antigravity** fingerprint bumped to agy CLI 1.5.1.
- **ZCode** lane added (executor, identity system prompt, device OAuth, usage
  reader, `glm-5.3`/`glm-5.3-flash` rows).

Not carried, with the reason: the CommandCode CLI-1.88 parity commit and the
session-identity commit were reverted — their converter rewrites did not apply
onto this fork's `buildCommandcodeBody`, so the imported tests pinned a message
shape this tree does not produce; HCNSec adds a second provider registry
(`provider_registry.go`) that conflicts with this fork's single `providers.go`;
Copilot's `/v1/messages` lane modifies a `github.go` executor this fork does not
have; and the `atmorouter`/`runcrate` model rows that arrived as context in the
ZCode commit name providers this fork never registered, so only `zcode` was
kept.

Verified: `go test ./...` green, integration suite green, `bun test src` 645,
`make build`, and a live `/v1/models` smoke check after the rebuild.
