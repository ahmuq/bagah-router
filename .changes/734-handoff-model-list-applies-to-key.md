### Handoff links apply their model list to the revealed key

The handoff form accepted "allowed models" and never applied it: a key created with only a name
(no allowlist, every model) stayed unrestricted after being shared through a handoff link whose
form named one model. The page even showed the key's real policy, so the form was promising a
restriction that did not exist.

- `POST /api/share-links` (kind `handoff`) with a non-empty model list now writes that list as the
  revealed key's allowlist and invalidates its auth cache.
- `PUT /api/share-links/{code}` does the same when the edit carries models, so narrowing (or
  swapping) the list after the fact actually narrows the key.
- An **empty** list means "leave the key's policy alone": blank input cannot be told apart from
  "I did not touch this", and wiping an operator's allowlist on a blank form is the worse mistake.
- The list endpoint returns the handoff key's allowlist under `models`, so the edit form prefills
  reality instead of the link's (usually empty) copy.
- The form shows a note on handoff links: the list applies to the key itself; limits and expiry on
  the public page are the key's own policy.
- Public prefix still applies: with a prefix the key's allowlist carries the public alias names,
  which is exactly what recipients call.

Verified: new handoff test (create restricts, edit narrows, empty leaves untouched), full
`go test ./...`, `golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`,
`vet-svelte` 69/69, `bun test` 646, oxlint clean.
