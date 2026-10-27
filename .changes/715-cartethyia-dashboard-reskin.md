### Dashboard reskin: Cartethyia's glass console

The Svelte dashboard now wears the visual system of
[`risunCodex/Cartethyia`](https://github.com/risunCodex/Cartethyia)'s console —
warm-paper light theme, deep-obsidian dark theme, floating glass rail and topbar,
monochrome accent — instead of the terracotta 9router skin. The React source was
read for its tokens, shell and primitives and re-implemented in Svelte 5; none of
it was transliterated, and no page logic or API call changed.

- **Tokens** (`web/src/index.css`): Cartethyia's palette is mapped onto this
  dashboard's existing token names, so ~3,500 call sites inherit the new theme
  without being edited. The `brand-*` scale is now an alias of the monochrome
  accent rather than terracotta, and an unlayered polarity rule paints
  `bg-brand-500`/`bg-primary` surfaces with `--app-accent-fg` — the 89 places
  that hard-code `text-white` next to the accent were white-on-white in dark
  mode otherwise.
- **Type scale**: the nine-step ladder (10/11/12/13/14/16/18/21/28) is bound to
  Tailwind's `text-xs`…`text-3xl`, with a pinned line height per step; overriding
  the size alone keeps the old ratio and silently changes leading.
- **Shell** (`App.svelte`, `Sidebar.svelte`, `TopBar.svelte`): a padded frame
  holding a glass rail and a glass topbar over a CSS-only ambient backdrop. The
  rail is one panel carrying the brand header (logo, version, update pill), the
  grouped navigation with 10px uppercase eyebrows, and a footer card. The
  topbar carries the page icon, title and one-line subtitle, with a theme toggle
  and the account menu on the right.
- **Primitives**: `Card`, `Button`, `Input`, `Toggle`, `Badge`, `Modal`, `Menu`,
  `MenuItem`, `Toasts`, `ThemeToggle` were re-cut to the 12px card / 9px control
  / 6px badge geometry and the accent polarity above. `Card` moved its padding
  from the outer box onto the body so the header divider spans the panel, and its
  density tightened (24px → 16px) to match the 13px body type.
- **Drawer-only controls**: `.topbar-icon-button` is unlayered CSS, so
  Tailwind's `md:hidden` lost the cascade and the drawer trigger/close button
  stayed visible on desktop. `.rail-toggle` / `.rail-close` carry the media query
  instead, and the two hard-coded indigo→purple CTA gradients in the endpoint
  view are now the shared accent button.

Verification: `cd web && bun run build` (CSS 115 → 137 KB raw, 19.8 → 21.6 KB
gzip; JS 1.36 MB raw / 350 KB gzip unchanged; `dist/` 5.0 MB), `make vet-svelte`
(0 unresolved identifiers, 77 errors = baseline), `make build`, and a browser pass
against the running gateway: shell renders at 1440×900 and 390×844, drawer opens
over a blurred backdrop, light/dark both legible, and Providers / Usage / Quota /
Settings / Endpoint render with the new primitives. `go test ./...` unchanged by
this diff; the three known macOS `sysctl kern.proc.pathname` failures still fail
for the environment reason recorded in §7.8.
