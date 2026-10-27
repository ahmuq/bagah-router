### Console finish: drawer, server-side status filter, process tiles, glass controls, Lucide

- **Request detail is a drawer**, not a centred dialog: it slides from the right
  so the table it came from stays visible, dims the shell, and closes on backdrop
  click or its footer button.
- **Status filtering moved to the server.** `GetRequestDetailsPaged` takes an
  `ok`/`error` predicate beside the period floor, the page and its total describe
  the same set, and the Details tab shows chips whose counts come from the
  window aggregate. `ok` folds the stored vocabulary (`""`, `ok`, `success`);
  anything else is an error. An unmapped status never hides a row from All.
- **Process health** (`GET /api/system/health`): uptime, RSS, CPU%, goroutines,
  Go version, platform, core count and pid; `proc.SelfUsage` reads them from
  `ps` on Unix and reports unavailable (not zero) on Windows. Overview gained a
  Process card and dropped its "no uptime" caveat.
- **Customization grew the reference's per-surface controls**: panel and
  chrome opacity/blur sliders (CSS custom properties consumed by the surface
  tokens), plus muted **video** backgrounds alongside images (still ≤12 MB,
  still IndexedDB-only).
- **Icons are Lucide now.** 380 Material Symbols spans across 61 files were
  replaced with `<Icon name=…>` through one mapping component; the 349 KB
  Material font, its `@font-face`, the vendor step that instanced it and its
  budget test were removed. Unknown names render a neutral circle instead of
  tofu. The map keeps the Material vocabulary so nav ids and stored settings keep
  working.

Verification: `go test ./...` green (new status-filter and latency tests),
`bun test ./src` 629 pass (the icon-font test now asserts the font is *absent*),
`make vet-svelte` 76 = baseline, `bun run build` (JS 1.36 → 1.42 MB raw,
+63 KB Lucide; CSS 138 KB; `dist/` 4.8 MB, font removed), and Playwright
screenshots of Overview / Providers / Usage / Settings / Model Lab in dark mode
with the new icon set.
