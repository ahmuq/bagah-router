### Upstream batch 1: streaming, translator and Claude correctness fixes

Twenty upstream commits merged forward, chosen because each is a fix rather
than a feature, and because this tree can carry it without the features it
never ported.

**Streaming.** `stream` now defaults to `false` when the request omits it, and a
non-stream answer that still carried SSE framing is unwrapped before the client
sees it — a request that asked for one JSON body used to receive a `data:`
prefix. Empty tool-call deltas are dropped before an id is assigned, so a
provider that announces a tool before naming it no longer produces a call the
client cannot dispatch. A reasoning-only stream counts as non-empty for combo
fallback: a seat that thought out loud but emitted no visible content was being
treated as a failed attempt. Upstream abandonment of the socket now aborts the
upstream call synchronously instead of waiting for the next read to notice, and
the stall watchdog takes a per-provider `stallTimeoutMs` instead of one
process-wide constant.

**Translator.** Tool schemas lose regex lookarounds before dispatch — OpenAI,
DeepSeek and strict JSON Schema validators answer 400 for a pattern Go accepted.
Truncated tool arguments are repaired instead of failing JSON marshalling, tool
argument aliases are re-healed and extraneous fields stripped, and the
Monitor/Skill/Grep hallucinations models emit are normalised into real
arguments.

**Claude.** Cache-control TTL order is fixed in both directions (an earlier
block carrying `5m`/`1h` markers must not precede the anchor), a `1h` system
anchor clears the client's earlier markers, cloaked tool names are no longer
double-suffixed across turns, final assistant whitespace is normalised after
compression, thinking temperature is only pinned when a sampling parameter is
actually present, and the Claude Code identity system block is dropped on real
Anthropic API requests.

**Providers and data.** Combo seat provider identity resolves from live
connections (a combo member whose provider was a custom node resolved to
nothing), `/v1/models` now publishes OpenRouter-format pricing, binary image
Content-Type is derived from the bytes rather than the declaration, SQLite WAL
sidecars are tightened, and `cooldownLong` is no longer attached to an
improperly formed request.

Not carried, with the reason:
`e442ba8a` needs the `internal/detection` package this tree never had;
`5f305977` was ported as the pricing base the combo fix builds on; the
session-affinity and image-edits tests shipped with two commits were dropped
because their APIs (`getSessionAffinity`, `fileToDataURI`) belong to features
this fork has not ported. Both production fixes are independent of them.

Verified: `go test ./...` green, the integration suite green (83s), `bun test
src` 645 pass, `make vet-svelte` 69 = baseline, `gofmt` clean on every touched
file, `make build`, and a live `/v1/models` check showing 74 of 88 entries
carrying `pricing` after the port.
