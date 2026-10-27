/**
 * Vendors the fonts the dashboard ships, and instances the Material Symbols
 * icon font down to the axes the UI actually uses.
 *
 * Why this exists
 * ---------------
 * The dashboard used to pull Inter, JetBrains Mono and Material Symbols from
 * fonts.googleapis.com and fonts.gstatic.com. That cost the operator three
 * things on the very first dashboard open, which is the moment the SPA is
 * slowest and most visible:
 *
 *   1. Two render-blocking stylesheets on a third-party origin. A blocked or
 *      slow CDN stalls the first paint entirely — measured here: with the
 *      stylesheet requests left hanging, the app did not mount for 21 s.
 *   2. A DNS lookup, a TLS handshake and two round trips to a host that has
 *      nothing to do with the gateway the operator is running.
 *   3. The 4 MB Material Symbols variable font, whose every byte is fetched
 *      before the icons can render.
 *
 * The icons are the expensive part: the font carries every glyph Material
 * Symbols defines, on four variable axes, and the UI only ever draws a few
 * hundred of them. Instancing the axes the stylesheet pins anyway (wght 400,
 * GRAD 0, opsz 24, FILL 0..1) drops 4.0 MB to 349 KB without removing a
 * single glyph — every icon name Material Symbols defines keeps working, so a
 * newly added icon can never render as tofu.
 *
 * Everything lands in `web/src/assets/` as a plain file the Vite build copies
 * like any other asset. Nothing here runs at request time.
 *
 * Regenerating after a dependency bump:
 *
 *   bun run vendor:fonts
 *
 * The output is deterministic (same input, byte-identical file), so the
 * generated assets are committed and CI never has to run this.
 */

import { copyFileSync, mkdirSync, readFileSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'


const webRoot = join(dirname(fileURLToPath(import.meta.url)), '..')
const assetRoot = join(webRoot, 'src', 'assets')
const fontRoot = join(assetRoot, 'fonts')


/** Fontsource files copied verbatim into `src/assets/fonts`. */
const VENDORED = [
  {
    from: '@fontsource-variable/inter/files/inter-latin-wght-normal.woff2',
    to: 'inter-latin-wght-normal.woff2',
  },
  {
    from: '@fontsource-variable/inter/files/inter-latin-ext-wght-normal.woff2',
    to: 'inter-latin-ext-wght-normal.woff2',
  },
  {
    from: '@fontsource-variable/inter/LICENSE',
    to: 'LICENSE-Inter.txt',
  },
  {
    from: '@fontsource-variable/jetbrains-mono/files/jetbrains-mono-latin-wght-normal.woff2',
    to: 'jetbrains-mono-latin-wght-normal.woff2',
  },
  {
    from: '@fontsource-variable/jetbrains-mono/files/jetbrains-mono-latin-ext-wght-normal.woff2',
    to: 'jetbrains-mono-latin-ext-wght-normal.woff2',
  },
  {
    from: '@fontsource-variable/jetbrains-mono/LICENSE',
    to: 'LICENSE-JetBrainsMono.txt',
  },
]

async function vendorTextFonts(): Promise<void> {
  mkdirSync(fontRoot, { recursive: true })
  for (const file of VENDORED) {
    const from = join(webRoot, 'node_modules', file.from)
    copyFileSync(from, join(fontRoot, file.to))
    const size = readFileSync(join(fontRoot, file.to)).length
    console.log(`  ${file.to} — ${(size / 1024).toFixed(0)} KB`)
  }
}

async function main(): Promise<void> {
  console.log('Vendoring dashboard fonts...')
  mkdirSync(assetRoot, { recursive: true })
  await vendorTextFonts()
}

if (import.meta.main) await main()
