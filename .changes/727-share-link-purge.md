### Delete a share link outright (besides revoke)

The share-links list only offered Revoke, which keeps the record (with `revokedAt`) so the list can
say a link was withdrawn. Operators also need the link gone.

- New `DELETE /api/share-links/{code}/purge` removes the KV record; the link disappears from the
  list and the public page answers 404. A second purge is a clean 404 rather than a resurrection.
- The "Hapus" button sits next to Revoke for every link (active or revoked) and confirms first,
  stating what purge does **not** do: keys the link already issued stay active — deleting a list
  entry must not silently kill a credential someone is using. Revoking those keys remains its own
  explicit action in the Keys tab.
- The purge is audited (`share_link.purged` with kind/label/issued-key count), so removing a record
  is itself recorded.

Verified: new lifecycle test (create → purge → public 404 → list empty → second purge 404),
`go test ./...` green, `golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`,
`vet-svelte` 69/69, `bun test` 646, oxlint clean; live smoke: purge of an unknown code answers 404.
