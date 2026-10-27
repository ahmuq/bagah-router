### Appearance and Share links get their own pages; share links are editable

Settings had grown into a single scroll holding server policy, the backup panel, the backdrop
customizer and share-link administration. Two sections moved out to pages of their own, and the
share-link form now edits in place.

- **Appearance** (`/dashboard/appearance`) — the backdrop card verbatim (upload/replace/clear, show
  toggle, opacity / blur / scale / panel & chrome alpha/blur). Still purely client-side: blob in
  IndexedDB, framing in localStorage, applied immediately.
- **Share Links** (`/dashboard/share-links`) — the enrollment list and its full form, with the
  public-prefix field, token windows and recipient notes. Nav entries sit above Settings; both
  pages are reachable under the same role gates and follow the existing hide/arrange rules.
- **Edit** — every row gained an Edit action that loads the link into the same form (`Update link` /
  `Cancel`, expiry defaults to "Keep current", kind and handoff key are immutable). Saved through
  the new `PUT /api/share-links/{code}`:
  - policy fields update in place (label, models, rpm/tpm/concurrency, daily/monthly/lifetime
    budgets, notes, prefix, expiry);
  - model changes **re-write the allowlist of every key the link already issued** — an operator
    removing a model means recipients lose it;
  - names already inside the public namespace are kept verbatim, so editing a prefixed link does
    not mint `bansos/bansos/…`; newly added real models get aliased;
  - the write is audited (`share_link.updated` with the changed-field list).
- The list endpoint now returns `dailyLimit`/`monthlyLimit`/`oneTimeLimit`/`modelPrefix`/`notes` so
  Edit can prefill, and the public contract regained its `label` key (dropped in an earlier port
  although the comment still promised it — older clients read that spelling).

Verified: new edit test (policy persisted, prefix applied once, issued-key allowlist synced, 404 on
unknown link), share-link suite green, full `go test`, `golangci-lint v2.15.0 --new-from-rev`
0 issues, `bun run build`, `vet-svelte` 69/69, `bun test` 646, oxlint clean; live smoke — both new
routes answer 200 and the PUT answers 404 for an unknown code.
