### Branding reaches the browser chrome: tab title, favicon and PWA name

The sidebar followed Application name / Logo URL, but the tab still read
"9router-go - High-Throughput AI Gateway" and kept the stock favicon — both come from
`index.html`, which no setting touched.

- New setting **`browserTitle`** (Settings → White-label branding → "Browser tab title"): the exact
  tab title. Empty falls back to `<appName> - High-Throughput AI Gateway`, then to the project
  default. Validated server-side like the other white-label fields (trimmed, ≤120 runes, control
  characters rejected; unusable stored values are dropped on read).
- A shell effect applies branding whenever settings load or change:
  - `document.title` and the `apple-mobile-web-app-title` meta;
  - every `rel="icon"` / `apple-touch-icon` link points at the logo (type attribute dropped so a PNG
    or SVG logo is accepted), and restores the built-in hrefs and types when the field is cleared;
  - the **PWA manifest** is rebuilt in place as a blob (name/short_name from the setting, icon from
    the logo with the right MIME type) and the default manifest is restored when branding is empty.
- Branding is per browser session only in the sense that it is re-applied on load from the stored
  settings; nothing is baked into the embedded bundle.

Verified: new `TestNormalizeBrowserTitle` (trim, empty, non-string, control chars, length cap), full
`go test ./...`, `golangci-lint v2.15.0 --new-from-rev` 0 issues, `bun run build`, `vet-svelte`
69/69, `bun test` 646, oxlint clean, dashboard E2E 50/50 against a rebuilt binary.
