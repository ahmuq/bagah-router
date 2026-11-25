### Dashboard: provider catalog served from the Go registry

Providers → the dashboard showed "Antigravity" but not "Antigravity CLI
(ACP)": the backend registry (`internal/providers/provider_registry.go`, port
of upstream #1261) has carried the `agy-acp` entry since the provider landed,
but the frontend kept a hand-maintained TypeScript literal
(`web/src/lib/providers.ts`) that was never regenerated. Every new provider
since (commandcode-goat, free-pi, kenari, opendesign, sensenova-intl,
synthetic, atmorouter, runcrate, deeprelay, keenable, …) was invisible in the
UI for the same reason.

Port of upstream c229d8cc: the literal is deleted and the catalog is fetched
from `GET /api/providers/catalog`, which reads the same Go registry the data
plane resolves providers from. One source of truth — a provider added to the
registry appears in the dashboard without a second edit.

- `internal/handlers/dashboard/provider_catalog.go` + routes in
  `dashboard/routes.go` and `router.go` (upstream parity).
- `web/src/lib/providers.ts` replaced by the loader (222 lines vs 2441);
  `App.svelte` boots `loadProviderCatalog()` inside the authenticated branch.
- Tests read the Go registry directly via `providers.registry-test.ts`
  (upstream's parser), so TS and Go cannot drift again.
- Artwork: `agy-acp.png` (Antigravity's, same family) and seeded placeholder
  PNGs for the other registry entries the catalog now exposes; the
  `ships artwork` test enforces coverage from now on.

Verified: `go test ./...` 71 pkgs ok; `bun test web/src` 692 pass / 0 fail;
`make vet-svelte` 0 unresolved, 69 errors (= baseline); `bunx oxlint
--deny-warnings` clean; `bun run build` 314 KB brotli JS (was 322 KB).
