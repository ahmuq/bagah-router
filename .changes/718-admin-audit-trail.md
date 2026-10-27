### Admin audit trail

Port of Cartethyia's console audit (`src/console/audit/`): every privileged dashboard mutation now
writes one `adminAuditLog` row saying who acted, what the action was, on which target, and which
keys changed — never the values.

- New `adminAuditLog` table (`internal/db/admin_audit.go`) with keyset-paginated reads: the opaque
  cursor is `base64(createdAt|id)` and the id tie-breaks so two audits in the same second cannot
  skip a row across pages. One-seek pruning indexes on `(created_at DESC, id DESC)` and `(action, …)`.
- Actor resolution (`internal/handlers/dashboard/audit.go`) is exactly as specific as the auth model
  allows: SSO name/email claims name the person, the local CLI token reads as `cli`, a bearer-key
  reservation reads as the session, and a login-off deployment records `local (login disabled)` +
  client IP so the trail never reads as unattributed. Client IP rides the detail JSON.
- Wired at the mutation sites: provider accounts (create/update/toggle/delete), API keys
  (create/rotate/toggle/revoke), combos (create/update/delete), network pools
  (create/update/delete), settings writes (`settings.runtime.updated` records key names only),
  gateway switch, console-password change, share links (create/revoke), database prune and vacuum,
  and the console-log clear (audited at the route, because a trail whose past can be erased
  silently is not a trail).
- New read endpoint `GET /api/audit-logs` (limit/cursor/action/actor) with an audit tab on the
  console-log page: newest first, human action labels (Cartethyia's vocabulary), load-older cursor
  paging, action/actor filters, expandable detail.

Verified: keyset pagination unit test (no overlaps/skips across pages, same-second tie-break,
action filter, empty-action rejection), full package tests for `internal/db` and
`internal/handlers/dashboard`, `bun run build`, `make vet-svelte` at baseline.
