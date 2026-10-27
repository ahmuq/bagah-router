### Share links: enrollment URLs for a key

A link an operator can hand to a recipient without mailing the secret by hand.
Opening `/share/<code>` shows that key, the gateway base URL, the expiry, a curl
snippet and a live "Test connection" against `/v1/models`.

- **Backend.** Links live in the `shareLinks` kv scope keyed by a 128-bit hex
  code. `POST /api/share-links` validates the key exists and is enabled and
  clamps the lifetime (7 days by default, 30 at most); `GET /api/share-links`
  lists them with derived status (`active` / `expired` / `revoked` /
  `key_disabled`); `DELETE /api/share-links/{code}` revokes. The public read
  `GET /api/share-links/public/{code}` is mounted outside the dashboard guard
  because the recipient has no session, and refuses with a code a client can act
  on: 404 `link_not_found`, 410 `link_expired` / `link_revoked`, 403
  `link_disabled` / `key_unavailable`.
- **The link is a bearer capability**, and the UI says so: expiry is mandatory,
  revocation is immediate, and a disabled key takes its links down with it. The
  code is the only thing protecting it, so it carries 128 bits of randomness
  rather than a guessable id.
- **Public SPA route.** `App.svelte` resolves `/share/<code>` before any session
  read and renders `ShareView` without the shell; the route is mounted to the
  embedded handler and the page reuses the backdrop and glass tokens.
- **Settings → Share links** creates, lists, copies and revokes links against the
  operator's active keys.
- **Icon map test.** With the Lucide sweep complete, `src/lib/icon-map.test.ts`
  reads the map out of `Icon.svelte` and every `name=` a view asks for (including
  the literals inside ternaries, minus comparison operands), so an unmapped name
  fails the suite instead of silently rendering a dot.

Verification: `go test ./...` green (new lifecycle test: create → list → public
read returns the key → revoke → 410; expired row → 410; unknown key / bad JSON →
400), `bun test ./src` 630 pass, `make vet-svelte` 76 = baseline, `make build`,
and a Playwright pass: the settings card created and revoked links, and a
logged-out context opened `/share/<code>`, saw the masked key, base URL, expiry
and curl, then the revoked copy after deletion.
