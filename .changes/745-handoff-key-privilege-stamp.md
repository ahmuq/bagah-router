### Handoff keys are stamped as share keys (dashboard privilege gap)

The dashboard gate refuses keys a share link minted, but a **handoff** link reveals a key created
elsewhere — it carried `shareLinkCode: ""`, so the gate could not tell it from an operator
credential. Whoever received the handoff URL could use that key against the dashboard: edit its own
limits, mint unrestricted keys, rotate secrets, read every link's handoff token.

- Creating or editing a handoff link now stamps the revealed key with the link's code
  (`SetApiKeyShareLinkCode`), invalidates its auth cache, and the existing gate rejects it as
  data-plane. No other provenance field is touched.
- Opening a handoff page retrofits the stamp on links created before this change, so an existing
  share does not stay privileged until someone edits it.
- Revoking the link now deactivates the revealed key with its family — the "Revoke" action confirms
  first, because it is a credential going dark, not a label change.

Verified: dashboard-auth test (stamped key → 403, un-stamped still passes for tooling), handoff test
(stamp on create, lazy stamp on public read, deactivation on revoke), full `go test ./...`,
`golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte` 69/69, oxlint clean.
