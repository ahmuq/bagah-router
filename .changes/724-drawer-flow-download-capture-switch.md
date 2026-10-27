### Drawer flow parity, telemetry download, and the capture switch where it is visible

**The capture switch was in a component nobody mounts.** The Payload Capture card had been added to
`SettingsView.svelte`, but the Settings tab renders `ProfileSettingsView.svelte` — the card was real
code in a dead view, which is exactly why it could not be found. The card now lives in the live
settings page (under Share links), with mode / depth / retention, live disk usage, and a
"Reclaim now" action; its three keys joined the explicit save payload, so an edit survives a
reload. The dead copy was removed rather than left to drift.

**Drawer rebuilt to the reference's information architecture:**
- **Flow and detail** — four hop nodes: *Client request in* (masked address, client key, surface,
  streaming), *Gateway* (duration, TTFT, resolve, tok/s, cache), *Upstream · provider* (account,
  model, masked upstream key, plus "answers as" when the upstream reported a different model), and
  *Response out* (status chip with explainer, token total, cost).
- **Session signals** — the three counters as cards (tool calls / images / attachments), zeros
  included so an empty grid says "none", not "not measured".
- **Copy per payload panel** — each of the four panels carries its own copy button in the header.
- **Download telemetry** — new endpoint `GET /api/usage/request-details/{id}/payload/download`
  (engine and dashboard groups) serves the captured frame as an attachment, falling back to the
  stored detail row when no frame exists.
- The raw metadata JSON block is gone: the reference has no such block, and keeping it next to the
  capture panels invited the exact confusion it caused ("copy json" read as the captured payload).

Verified: `go build`, `go test ./internal/handlers/`, `bun run build`, `vet-svelte` 69/69,
`bun test` 646, oxlint clean; live smoke — download endpoint answers 404 JSON for an unknown id and
settings round-trip keeps `payloadCaptureMode`.
