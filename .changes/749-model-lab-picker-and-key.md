### Model Lab: a searchable model picker, and a key prompt that means it

Two problems, one cause each.

**The key prompt fired when the key was fine.** `handleUnauthorized` deleted
`9router_key` on any dashboard 401. That value is the operator's own engine
credential — the one the lab, the endpoint card and every `curl` in the docs
use — not a dashboard session token, and a 401 from a settings probe or an
admin-only route says nothing about it. So the lab asked for a new key after
unrelated dashboard calls, and a stale cookie deleted a working key outright.
Session tokens (`9router_auth`) are still cleared there; the engine key is now
cleared only by the surface that owns it.

The lab's own gate follows the same rule: it offers a replacement only when
`/v1/models` itself answers 401/403, names the reason the gateway gave, and
says which key was refused (`sk-abc12345…`). A gateway that merely cannot list
models reports that instead — minting a key never fixes an upstream fault.

**The model select was a scroll list.** 88 ids in a native `<select>` is a list
whose only lookup is scrolling. It is now a dialog with a filter (matches on the
whole id, several space-separated terms must all match), a `5 of 88 models`
count, results grouped by provider prefix, the current selection marked, and
Enter selecting the single match. The trigger button shows the chosen id and the
catalog size.

Selecting a model also survives a catalog change: a session that remembers a
model the gateway no longer publishes re-points at the first published model
instead of failing every later send with a model-not-found nobody can explain.

Verified: `bun test src` 638 pass (new case pins that a dashboard 401 keeps the
stored key), `make vet-svelte` 69 = baseline, `go test ./...` green, and a
Playwright pass: a revoked key shows "The gateway refused the stored key
(sk-revoke…)…" with Replace, replacing clears the banner, the picker lists 88
models / 5 for `claude` / 1 for `haiku`, and a pick lands in the trigger button.
