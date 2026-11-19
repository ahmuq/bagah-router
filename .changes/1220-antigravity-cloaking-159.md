### Antigravity cloaking aligned with the live agy 1.5.9 capture

Every fingerprint the gateway presents to Google now matches what the real
`antigravity/cli 1.5.9` sends on the wire, captured through a TLS MITM against
`daily-cloudcode-pa.googleapis.com` on 2026-11-16:

- `cli 1.5.9`, IDE `2.24.0`, `cl=1021519450`, Codex `0.167.1`,
  `maxOutputTokens` cap 65536 (the old 64000 was a fingerprint in itself —
  no real client sends it).
- **Numeric `sessionId` in the inner body.** The official CLI scopes every
  cascade to an integral conversation id sent as a JSON string. An id that is
  already integral passes through; anything else becomes the first 63 bits of
  its SHA-256 as `-<decimal>` (upstream `toNumericSessionId`). Blank or
  oversized input is omitted rather than collapsed onto one shared bucket — a
  single bucket for the whole gateway is a fingerprint no official client
  produces. Both the agent lane and the image lane carry it now, and the
  image lane's request-id ladder is seeded from the same session.
- **`thinkingLevel` enum casing** (`HIGH`, not `high`), applied as a scoped
  byte substitution on the marshalled inner body so a thought signature on a
  functionCall part is never re-encoded.
- **`systemInstruction` (camelCase)** on the Gemini request struct, plus the
  `sessionId` member for the Antigravity lane. The snake_case spelling was
  accepted by protojson but is a fingerprint no official client presents.

One wiring gap this surfaced: the main `WrapForAntigravity` call in
`proxy.ForwardGemini` still passed no session, so the numeric id was only
computed on the 429-retry path. Both call sites now forward
`handlerutil.GetSessionID(ctx)`.

Pinned by black-box tests through the public API: numeric-session conversion
(integral pass-through, hashing, blank/oversized rejection), thinking-level
casing surviving the full wrap, and image-lane session scoping.

Why this matters for ban risk: every field above is a discriminator between
"real 1.5.9 CLI" and "something else". The fewer of those Google can point
at, the weaker any account-level action against the gateway's traffic.
