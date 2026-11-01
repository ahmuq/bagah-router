### Model probe: the row says what happened, a toast says it out loud

The per-model Test button was an icon that appeared on hover and reported its
verdict with another icon — a green check, or a red one that a list of fifty
models hides completely. The button now carries a label (`Test` → `Testing…` →
`820ms` / `Fail` / `Blocked`), keeps the last latency in its tooltip, and
probes the **qualified** id: the section's Thinking level is part of the model
id a client writes (`model(high)`), so testing the bare id tested a request
shape the operator never sends.

Every finished probe also raises a toast with a Copy action, so the answer
survives after the row scrolls away:

- **Pass** — `provider/model · END 820ms`, then the upstream's own model id
  (shown verbatim; a probe answered by a different model than it asked for is
  the finding, and falling back to the requested id would report the ask as the
  answer) and the first slice of text the model returned.
- **Fail** — `provider/model probe failed`, body is the upstream sentence.
- **Blocked** — the same, as a warning, naming the cooldown's end.

`/api/models/test` grew `sample` and `reportedModel`, both read out of the
probe's own response. A reasoning model that spent its budget thinking reports
its reasoning text as the sample rather than "no sample"; an embedding or image
probe reports neither field instead of inventing them.

Enable/Disable/Delete/limits-save on the same panel now answer with a toast too
— three of them used to `alert()` or fail silently into the console.

Verified: `go test ./internal/handlers/media/` (new table test pins the sample
and upstream-model extraction, including the reasoning fallback and the
embedding case), `bun test src` 637 pass, `make vet-svelte` 69 = baseline, and a
Playwright pass on a mocked probe: the button goes `Test → 820ms`, the success
toast reads `cc/claude-opus-5-5 · END 820ms / Upstream answered as
claude-opus-5-5 / Hello there, this is a probe.` with a working Copy, a blocked
probe turns amber with the cooldown text, and selecting `Thinking: High` makes
the probe send `cc/claude-opus-5-5(high)`.
