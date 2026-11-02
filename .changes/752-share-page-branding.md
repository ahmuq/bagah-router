### The public share page follows the white-label identity

`/share/<code>` rendered outside the dashboard shell, so none of the branding
the operator had configured reached it: the tab still read
`9router-go - High-Throughput AI Gateway` on an install named "Cobain", and the
header showed a generic key icon with the link's label. The page never fetched
`/api/branding` — the pre-auth endpoint that exists for exactly this — so the
only name available to it was the built-in one.

The page now reads that endpoint on mount and applies three things from it:

- **Tab title** — `browserTitle`, else `<appName> - High-Throughput AI Gateway`.
- **Favicon** — the configured logo, with the `type` attribute dropped so a
  PNG logo in a slot declaring `image/svg+xml` still renders.
- **Header** — the logo beside the app name, with the share link's own label
  kept as a smaller line beneath it (the recipient still needs to know which
  grant they opened).

A failed branding read leaves the page working and unbranded rather than
failing: this is a public page whose only job is to hand out a key.

Verified on a local install with `appName=Cobain Test`, `browserTitle=Cobain
Deh Test`, `appLogoUrl=/favicon.svg`: the share page title became `Cobain Deh
Test`, the header rendered the logo with `Cobain Test`, the link label stayed as
the subtitle, and neither the tab nor the body contained `9router-go`. Settings
and the test link were restored afterwards. `bun test src` 645 and the dashboard
suite stay green, `make vet-svelte` 69 = baseline.
