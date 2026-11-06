### Per-request token-saver bypass and stream generation-rate metrics

- `X-9Router-Token-Saver: off|0|false|bypass` (case-insensitive, surrounding
  whitespace ignored) now opts a single request out of every token saver — RTK,
  Caveman input/instructions, Ponytail, ADHD, the injection-guard scan, Headroom,
  and the system prompt prefix/suffix. The header is read on
  `/v1/chat/completions`, `/v1/messages`, and `/v1/responses`; the flag rides on
  the request context so it reaches `applyTokenSavers` in the fallback/combo
  lane, where the bypassed body is forwarded byte-for-byte with zero tokens
  saved. Any other value (including absent, `true`, `1`, `on`) leaves the
  operator's saver settings in charge — default behaviour is unchanged.
- Streaming turns now record output generation rate: `StreamMetrics` gained
  `OutputTokens`, `FirstToken`, `LastToken`, and `MaxGapMs`, with `NoteOutput`
  stamping each streamed chunk and `TokPerSec`/`ElapsedMs` deriving the rate.
  Chunks are timed in the Chat Completions forward lanes (passthrough and Claude
  translation) and, for executor-backed providers, through a `streamNoteWriter`
  wrapped around the response buffer — the SSE wire protocol is untouched and no
  timer or sleep is added to the hot path. The usage log line now carries
  `tok_per_sec` and `max_gap_ms`.
- Why: operators need a per-request escape hatch when a saver mangles a payload
  (a one-off prompt, a tool result whose exact bytes matter), and a stream's
  tok/s and widest inter-chunk gap are the two numbers that distinguish a slow
  model from a stalling provider.
- Ports upstream PR #956 (`56e94f8f`) and PR #947 (`f817fe51`).
- Verify: `go build ./internal/...`; `go test ./internal/handlers/chat/
  ./internal/handlers/shared/ ./internal/usagetracker/ -count=1`. New tests:
  `TestApplyTokenSavers_BypassHeader`, `TestApplyTokenSavers_NonBypassValueStillProcessed`,
  `TestIsTokenSaverBypassValue`, `TestTokenSaverBypassContext` (chat),
  `TestHandleResponses_TokenSaverBypass` (chat, end-to-end through a fake
  upstream), `TestStreamMetrics_TokPerSec` and `TestStreamMetrics_NilReceiver`
  (shared).
