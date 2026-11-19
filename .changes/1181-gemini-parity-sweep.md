### Gemini parity sweep: the last four upstream fixes

The three remaining Gemini commits are in, plus one more that turned out to be
already carried:

- **Gemini 4 Hydrogen (`c69c20da`, #1181).** New top thinking tier:
  `low|medium|high|xhigh` — one step above Argon, thinking cannot be disabled.
  Registered on gemini, vertex, gc/gemini-cli, ag/antigravity, gh/github with
  intro pricing $4/$20 (cache 95 % off), pinned by a wiring test that covers
  caps, levels, clamp behaviour and pricing in one table.
- **Long decode.** A Hydrogen non-stream response ending
  `finishReason: CONTINUATION` + `continuationToken` is now followed through up
  to 16 chained requests, each resuming from the token. An intermediate
  failure returns the best body read so far — a truncated answer beats no
  answer.
- **Antigravity fake-quota 429.** A bare `RESOURCE_EXHAUSTED` (no
  `QUOTA_EXHAUSTED` / `RATE_LIMIT_EXCEEDED` / "Individual quota reached")
  means the backend rejected the *systemInstruction shape*, not the quota.
  `ForwardGemini` retries once with the systemInstruction folded into
  `contents[0]` — through `jsontext.Value`, so every untouched member keeps
  its bytes and a tool call's thought signature is never re-encoded. An
  explicit quota 429 and a gemini-cli connection never take the retry; a
  failed retry returns the *original* 429 so the combo loop can rotate.
  Three httptest tests pin retry / no-retry / fallback.
- **Thought summaries by default (`103305ab`, #1021).** The Gemini translator
  now builds `thinkingConfig` through the unified thinking intent instead of
  the old budget chain: level clamped to the model's advertised set,
  `includeThoughts` defaults to true whenever thinking is active, so thought
  summaries stream during thinking and the stall watchdog stops killing the
  connection. Opt out with `include_thoughts: false`. A body that never asked
  keeps the old budget wire byte for byte.

And the one that was already done: **#1040 (response_format → structured
output)** was carried by an earlier port — `geminiResponseFormat` maps
`response_format` onto `responseMimeType`/`responseJsonSchema`; the upstream
commit's fragment now exists alongside it.

Also fixed on the way: a remote `image_url` on a Gemini lane sent
`mimeType: "image/*"`, which Antigravity answers with
`400 Unsupported mime type`. The fallback now infers a concrete type from a
fixed extension set (jpg/webp/gif/bmp → png default); the URL contributes the
extension only, never the emitted string.

Verified: `go test ./...`, integration suite, 5/5 CGO_ENABLED=0 cross targets,
687 web tests, svelte ratchet at baseline.
