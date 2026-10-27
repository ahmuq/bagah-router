### Console backdrop: a background layer, and assets that actually ship

The dashboard had a tinted page colour behind its glass panels and nothing to
refract. It now has the layer the reference console has, with the artwork
replaceable from Settings.

- **`web/public/app-backdrop.svg`** is an original dusk-over-water scene drawn in
  gradients (≈5 KB, no licence attached). The reference bundles a character
  illustration that is not ours to redistribute; this keeps the same job — a lit
  horizon behind frosted panels — and an operator can drop in any wallpaper.
- **Settings → Appearance** uploads an image (PNG/JPEG/WebP/AVIF, ≤12 MB), stores
  it as a Blob in IndexedDB, and controls opacity, blur and zoom. The settings
  live in localStorage and are applied as CSS custom properties on `<html>`, so a
  slider repaints one composited layer instead of re-rendering the tree. "Use
  default" returns to the bundled art.
- **The shell is glass rather than paint**: `--app-surface` carries alpha and
  `.app-shell-root .bg-surface` gains a backdrop blur, so the horizon reads
  through a large panel without hurting text contrast. The night artwork is
  dimmed in the light theme instead of being hidden.
- **Every embedded top-level asset is routed**, not just the four names the
  router listed. `app-backdrop.svg` was embedded, served by `web.Handler()`, and
  still answered 404 because only `/favicon.svg`, `/icons.svg`, `/sw.js` and the
  manifests had routes — the page silently fell back to a flat colour. The router
  now iterates `web.StaticPaths()` (the bundle's own top-level files), and
  `web/embed_static_paths_test.go` fails if the backdrop, favicon, service worker
  or manifest drops out of that list.

Verification: `go test ./web/` (new asset-routing test), `bun test ./src`,
`make vet-svelte` (77 errors = baseline), `bun run build` (CSS 137 KB raw /
21.6 KB gzip), and a Playwright pass at 1440 px: the horizon shows behind the
topbar, the gap between panels and through the Usage card, and the Appearance
card previews the art at 60% opacity with 2 px blur.
