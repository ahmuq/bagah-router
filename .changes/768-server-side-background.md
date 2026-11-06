### The dashboard backdrop reaches every device

Customising the background changed only the browser that made the change: the
image was a Blob in that browser's IndexedDB and the framing knobs were
localStorage. Every other machine kept the bundled artwork, so an upload looked
broken rather than per-device.

The artwork and its framing are now gateway settings:

- `POST /api/settings/background` stores the file under `DATA_DIR/uploads`
  (PNG/JPEG/WebP/GIF/AVIF/MP4/WebM, 12 MB cap enforced on the bytes read) and
  writes `appBackgroundUrl`, `appBackgroundType` and a bumped
  `appBackgroundRevision`; `DELETE` clears all three and removes the file.
  `/uploads/*` serves it with the real media type, range support and a
  revision-keyed URL, so a replaced file is re-fetched instead of coming back
  from cache. SVG is refused: it is a script container, not a wallpaper.
- `/api/branding` publishes the same three values, so the login screen — which
  has no session yet — draws the operator's artwork too.
- `web/src/lib/background.svelte.ts` prefers the served artwork over any legacy
  IndexedDB blob (kept as a fallback, so an upgrade does not blank a working
  backdrop), and the framing knobs are saved to settings 500 ms after the last
  change and adopted once per page load — a later settings refresh cannot undo a
  slider the operator just moved.
- Tests: upload → serve → branding → replace (old extension removed, revision
  bumped) → video served as `video/mp4` → clear, plus SVG rejection and
  non-backdrop paths answering 404.

Verified in Chromium with a fresh context (no storage, mobile viewport): before
login the page already paints `/uploads/backdrop.png?v=1`, and after login it
renders at the saved 40% opacity / 6 px blur. Go: dashboard + db packages green.
