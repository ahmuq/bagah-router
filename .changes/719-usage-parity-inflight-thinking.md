### Usage page parity: in-flight pill, thinking level, live states

Closes the visible gaps against the Cartethyia usage page: the request table now carries the live
in-flight line and the requested thinking level, and the pill no longer disappears when the feed
dies.

- In-flight pill parity: `N in flight · M IPs`, always rendered — a pulsing green dot while the
  usage stream is connected, grey with the last seen value when disconnected, with a tooltip
  explaining load vs shape. The tracker (`internal/usagetracker`) now counts in-flight requests per
  client address (entries live only while their request is in flight, so a client-supplied address
  can never become an unbounded key set) and the SSE frame carries `pending.count`/`pending.ips`.
- Requested thinking level (a.k.a. Cartethyia's `requestedEffort`): the effort knob is read from
  every request dialect — `reasoning_effort` (OpenAI chat), `reasoning.effort` (Responses),
  `thinking.budget_tokens` (Anthropic; budget mapped onto the none/low/medium/high/max ladder),
  `generationConfig.thinkingConfig` (Gemini `thinkingLevel`/budget) — normalized to Cartethyia's
  canonical set (none/minimal/low/medium/high/xhigh/max, `auto` kept verbatim), stored as
  `reasoningEffort` on the request detail row, surfaced by the list projection, and rendered as a
  purple chip in the table's status cell plus a "Thinking" card in the request drawer. An unknown
  coined level passes through verbatim rather than being folded to empty.
- Empty states and statuses keep the reference's vocabulary (`streaming`/`non-streaming`,
  status chips with counts).

Verified: `bun run build`, `make vet-svelte` at baseline, `bun test` (646 pass), coverage from the
new payloadcapture/db unit tests for the effort mapping and SSE fields read by real dashboards.
