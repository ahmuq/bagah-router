### Share keys carry provenance, and revoking a link revokes its family

Ported the reference's issued-child contract (`share-store.ts:434-535`,
`share-router.ts:345-392`): an enrollment key is attributable and a revoked link cannot leave working
credentials behind.

- `apiKeys` gained four provenance columns (additive schema): `parentKeyId`, `shareLinkCode`,
  `issuedClientIp`, `issuedClientIpKey`. They are carried by `models.APIKey`, read back by every key
  lookup, and exposed by `/api/keys`.
- Issuing a key now records which link minted it, the parent key when the link has one, and the
  claiming address — canonicalized exactly like the reference (`IPv4-mapped → IPv4`, prefixed key
  strings such as `ipv4:203.0.113.7`). **An issue without a determinable client address is refused
  with 503 `client_ip_unavailable`**: an unattributable child key is an audit hole.
- Revoking a link now deactivates every key the link minted (`DeactivateShareKeys`) and reports the
  count (`revokedKeys`, also in the audit row). The reference revokes parent and children in one
  transaction; this is the same guarantee expressed through the link's own family key.
- The keys table shows a muted provenance line under the key name — `shared · <code>… · from <ip>`
  — so an operator can tell where a credential came from without opening the share page.
- Deliberately still NOT a one-device rule: the reference records the address and enforces nothing
  with it. Dedupe remains the recipient browser keeping its issued key in localStorage; a second
  browser/device mints a second key, exactly as upstream behaves.

Verified: new test (provenance fields populated from the request address, canonical key form,
family deactivation on revoke with count), share-link suite green, full `go test ./...`,
`golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte` 69/69,
`bun test` 646, oxlint clean; live smoke — `/api/keys` serves the new fields (old keys carry empty
provenance, as expected).
