### Upstream sync: Antigravity protective pause, Claude-native combo passthrough, tool-call finish reason

Three fixes from upstream's `v1.9.16-exp.13` window. All three needed a manual
resolution because the fork's combo and forward paths have diverged; the
adaptations are listed so the next sync does not rediscover them.

- **A `TOS_VIOLATION` parks the whole Antigravity pool** (upstream `7868e4cb`,
  #1093). The first ban detected anywhere — a chat attempt or a dashboard
  probe — starts a six-hour pool-wide pause, and the combo loops skip
  Antigravity members while it is active, so a ban sweep cannot rotate through
  the remaining accounts one by one. The pause is a process-wide state machine
  (`TriggerProtectivePause`, `IsProtectivePauseActive`,
  `ResetProtectivePause`) that only ever extends; expiry reads as inactive
  without clearing the deadline. Upstream's helper had an `else` after a
  `return`, rewritten to a guard clause to match this repo's lint rules.
  *Adaptation*: upstream's skip block sits beside `candidateCtx`/`seatBudgetMs`,
  which this fork's combo loops do not have; the guard was inserted after the
  provider-availability check in both the chat and the Messages lane instead.
  A skip also records a retryable `503 provider_paused` when no earlier error
  exists, so a combo whose only members are paused Antigravity accounts tells
  the client why instead of ending in "all combo models failed: no valid
  entries" — which reads as a configuration mistake.
- **A dashboard probe can arm the pause too.** "Test Connection" on a banned
  Antigravity account detects the same `TOS_VIOLATION` and starts the six-hour
  window, because that is where the ban is usually discovered first. The
  dashboard read (`verificationUrl`) is unchanged; the pause clears on its own
  after six hours, or immediately through `ResetProtectivePause` (tests).
- **A Claude-native combo member answers without translation** (upstream
  `f1865a3e`, #1096). Translating an upstream already-Claude SSE stream yields
  zero chunks, so the turn burned the zero-content fallback and the client saw
  an empty body. `TranslateResponse` is now computed per member:
  `!claudeNativeMember(provider) && !IsResponsesClient(ctx)`. *Adaptation*:
  upstream decided this with `provider == "claude" || "anthropic" ||
  servesClaudeMessages(cfg)`, but a custom `anthropic-compatible-*` node has no
  registry entry, so `cfg` is nil and the predicate missed it — the exact case
  the upstream test stages. The fork already treats that prefix as Messages-
  speaking for the beta-flag rule in `fallback.go`, so `claudeNativeMember`
  uses the same prefix in addition to the registry format.
- **A tool-calling turn no longer ends with `finish_reason: "stop"`** (upstream
  `ae505719`, #1080). vLLM (and lanes that behave like it) end a named
  `tool_choice` turn with `stop`; agent loops read that as the final answer and
  stop calling tools. `translator.NormalizeToolCallFinish` rewrites the reason
  before any client dialect is rendered, so OpenAI clients, the Responses
  bridge and Claude's `stop_reason: tool_use` all agree. *Adaptation*:
  upstream's hunk also called `jsonfence.ApplyContents`, a package this fork
  does not carry; that line was left out rather than importing the dependency
  transitively.

Verified: `go test ./internal/providers/ ./internal/translator/
./internal/handlers/chat/` and the full suite, plus the ported
`TestHandleMessagesCombo_ClaudeStreamingPassthrough`, the protective-pause
state-machine tests, and a table test for `claudeNativeMember` that pins the
custom-node prefix case a registry-only check misses.
