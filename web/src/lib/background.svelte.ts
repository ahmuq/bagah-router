/**
 * The console's background layer.
 *
 * The framing knobs (opacity, blur, scale, glass alphas) are client preferences
 * in localStorage so they can be read synchronously at boot; the artwork itself
 * is a server setting. That split is deliberate: while the image was a Blob in
 * this browser's IndexedDB, an upload changed only the device that made it —
 * every other machine kept the bundled art and the operator saw a setting that
 * "did not apply". The file now lands under DATA_DIR/uploads and every dashboard
 * receives its URL through /api/settings (and /api/branding for the login
 * screen), with a revision that busts the cache on replacement.
 *
 * A browser may still hold an IndexedDB blob from the previous version; it is
 * used as a fallback only when the server publishes no artwork, so an upgrade
 * does not blank a backdrop that already worked.
 *
 * `apply()` publishes the result as CSS custom properties on `<html>`, so
 * changing the opacity repaints one composited layer instead of re-rendering
 * the Svelte tree. The default artwork is `public/app-backdrop.svg` — original,
 * a few kilobytes, and replaceable by the operator.
 */
const STORAGE_KEY = '9router-background'
const DB_NAME = '9router-appearance'
const DB_STORE = 'assets'
const BLOB_KEY = 'background'
/** A 40 MB wallpaper decodes to ~160 MB in the compositor on a 1 vCPU box. */
const MAX_UPLOAD_BYTES = 12 * 1024 * 1024
export const DEFAULT_BACKGROUND_URL = '/app-backdrop.svg'

/** The server-published artwork, as /api/settings or /api/branding send it. */
export interface ServedBackground {
  url?: string
  kind?: 'image' | 'video'
  revision?: number
}

export interface AppBackground {
  readonly enabled: boolean
  /** 0–100: how strongly the artwork shows through the page colour. */
  readonly opacity: number
  /** 0–40 px: how hard the artwork itself is blurred. */
  readonly blur: number
  /** 100–180 %: cover zoom. */
  readonly scale: number
  readonly hasCustom: boolean
  /** Bumps on every upload so a replacement reloads even while one is set. */
  readonly revision: number
  /** How opaque the card surface is over the artwork (0–100). */
  readonly cardsAlpha: number
  /** How far the card blurs what is behind it (0–40 px). */
  readonly cardsBlur: number
  /** Same two knobs for the rail and topbar. */
  readonly chromeAlpha: number
  readonly chromeBlur: number
}

export const BACKGROUND_DEFAULTS: AppBackground = {
  enabled: true,
  // The bundled artwork is a night scene, so a reference-sized 20% would be
  // indistinguishable from the page colour behind it; 48% is where the horizon
  // reads through the glass without competing with the panels.
  opacity: 60,
  blur: 2,
  scale: 100,
  hasCustom: false,
  revision: 0,
  cardsAlpha: 84,
  cardsBlur: 18,
  chromeAlpha: 66,
  chromeBlur: 18,
}

function clamp(value: unknown, min: number, max: number, fallback: number): number {
  const n = typeof value === 'number' ? value : Number(value)
  if (!Number.isFinite(n)) return fallback
  return Math.min(max, Math.max(min, Math.round(n)))
}

/** Repairs anything read back from storage; exported for its unit test. */
export function normalizeBackground(raw: unknown): AppBackground {
  const source = (raw && typeof raw === 'object' ? raw : {}) as Partial<AppBackground>
  return {
    enabled: source.enabled !== false,
    opacity: clamp(source.opacity, 0, 100, BACKGROUND_DEFAULTS.opacity),
    blur: clamp(source.blur, 0, 40, BACKGROUND_DEFAULTS.blur),
    scale: clamp(source.scale, 100, 180, BACKGROUND_DEFAULTS.scale),
    hasCustom: source.hasCustom === true,
    revision: clamp(source.revision, 0, Number.MAX_SAFE_INTEGER, 0),
    cardsAlpha: clamp(source.cardsAlpha, 0, 100, BACKGROUND_DEFAULTS.cardsAlpha),
    cardsBlur: clamp(source.cardsBlur, 0, 40, BACKGROUND_DEFAULTS.cardsBlur),
    chromeAlpha: clamp(source.chromeAlpha, 0, 100, BACKGROUND_DEFAULTS.chromeAlpha),
    chromeBlur: clamp(source.chromeBlur, 0, 40, BACKGROUND_DEFAULTS.chromeBlur),
  }
}

function read(): AppBackground {
  if (typeof localStorage === 'undefined') return { ...BACKGROUND_DEFAULTS }
  try {
    return normalizeBackground(JSON.parse(localStorage.getItem(STORAGE_KEY) ?? 'null'))
  } catch {
    return { ...BACKGROUND_DEFAULTS }
  }
}

function persist(next: AppBackground): void {
  try {
    localStorage.setItem(STORAGE_KEY, JSON.stringify(next))
  } catch {
    // Private mode or a full quota: the in-memory copy still drives this
    // session, which is better than refusing the change outright.
  }
}

let state = $state<AppBackground>(read())
// $state, not a plain binding: backgroundMedia() is read through $derived in
// the shell and the login screen, and a non-reactive objectURL left the video
// wallpaper invisible until some other state happened to repaint.
let objectURL = $state<string | null>(null)
let mediaKind = $state<'image' | 'video'>('image')
/** URL of the server-stored artwork, '' when the operator has none. */
let servedURL = $state('')
let servedKind = $state<'image' | 'video'>('image')
let servedRevision = $state(0)

export function backgroundMedia(): { url: string; kind: 'image' | 'video' } | null {
  if (servedURL) return { url: servedURL, kind: servedKind }
  return objectURL ? { url: objectURL, kind: mediaKind } : null
}

export function backgroundSettings(): AppBackground {
  return state
}

/** Publishes the current settings to CSS. Safe to call before/without IndexedDB. */
export function applyBackground(): void {
  if (typeof document === 'undefined') return
  const root = document.documentElement
  // A video is painted by its own element in the shell; the CSS layer behind it
  // must not also draw a still frame, or the two fight over the same glass.
  const url = servedURL
    ? servedKind === 'image'
      ? servedURL
      : 'none'
    : objectURL ?? DEFAULT_BACKGROUND_URL
  root.style.setProperty('--app-bg-image', `url("${url}")`)
  root.style.setProperty('--app-bg-opacity', state.enabled ? (state.opacity / 100).toFixed(2) : '0')
  root.style.setProperty('--app-bg-blur', `${state.blur}px`)
  root.style.setProperty('--app-bg-scale', (state.scale / 100).toFixed(2))
  root.style.setProperty('--glass-cards-alpha', String(state.cardsAlpha))
  root.style.setProperty('--glass-cards-blur', `${state.cardsBlur}px`)
  root.style.setProperty('--glass-chrome-alpha', String(state.chromeAlpha))
  root.style.setProperty('--glass-chrome-blur', `${state.chromeBlur}px`)
  root.dataset.bgActive = state.enabled ? 'true' : 'false'
}

/*
 * IndexedDB reports completion through events, not a promise. The build targets
 * ES2023 (older Safari on a phone still opens this dashboard), so
 * `Promise.withResolvers` is not available; one executor helper here keeps the
 * rest of the module linear.
 */
function requestResult<T>(request: IDBRequest<T>): Promise<T> {
  return new Promise((resolve, reject) => {
    request.onsuccess = () => resolve(request.result)
    request.onerror = () => reject(request.error)
  })
}

function transactionDone(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve()
    tx.onerror = () => reject(tx.error)
  })
}

function openDB(): Promise<IDBDatabase> {
  const request = indexedDB.open(DB_NAME, 1)
  request.onupgradeneeded = () => {
    const db = request.result
    if (!db.objectStoreNames.contains(DB_STORE)) db.createObjectStore(DB_STORE)
  }
  return requestResult(request)
}

async function readBlob(): Promise<Blob | null> {
  const db = await openDB()
  try {
    const result = await requestResult(db.transaction(DB_STORE, 'readonly').objectStore(DB_STORE).get(BLOB_KEY))
    return result instanceof Blob ? result : null
  } finally {
    db.close()
  }
}

async function writeBlob(blob: Blob): Promise<void> {
  const db = await openDB()
  try {
    const tx = db.transaction(DB_STORE, 'readwrite')
    tx.objectStore(DB_STORE).put(blob, BLOB_KEY)
    await transactionDone(tx)
  } finally {
    db.close()
  }
}

async function deleteBlob(): Promise<void> {
  const db = await openDB()
  try {
    const tx = db.transaction(DB_STORE, 'readwrite')
    tx.objectStore(DB_STORE).delete(BLOB_KEY)
    await transactionDone(tx)
  } finally {
    db.close()
  }
}

function swapObjectURL(blob: Blob | null): void {
  if (objectURL) URL.revokeObjectURL(objectURL)
  objectURL = blob ? URL.createObjectURL(blob) : null
}

/**
 * Applies the artwork the server published. Called from the boot settings read;
 * the revision is part of the URL so a replaced file is fetched again instead
 * of being served from cache under an unchanged name.
 */
export function applyServedBackground(next: ServedBackground | null | undefined): void {
  const url = (next?.url || '').trim()
  const revision = next?.revision || 0
  if (!url) {
    // Cleared on the server: drop the published artwork, but keep any legacy
    // blob so an upgraded browser does not lose a backdrop that still works.
    if (servedURL !== '') {
      servedURL = ''
      servedKind = 'image'
      servedRevision = 0
      applyBackground()
    }
    return
  }
  if (url === servedURL && revision === servedRevision) return
  servedURL = `${url}${url.includes('?') ? '&' : '?'}v=${revision}`
  servedKind =
    next?.kind === 'video' || next?.kind === 'image'
      ? next.kind
      : /\.(mp4|webm)$/i.test(url)
        ? 'video'
        : 'image'
  servedRevision = revision
  applyBackground()
}

/**
 * Restores a stored image at boot. The default artwork is already drawn by
 * CSS, so a missing blob (fresh install, private mode) is not an error.
 */
export async function initBackground(): Promise<void> {
  applyBackground()
  if (typeof indexedDB === 'undefined') return
  try {
    const blob = await readBlob()
    if (!blob) return
    swapObjectURL(blob)
    mediaKind = blob.type.startsWith('video/') ? 'video' : 'image'
    state = { ...state, hasCustom: true }
    applyBackground()
  } catch {
    // No IndexedDB access: keep the default artwork.
  }
}

export async function setBackgroundImage(file: File): Promise<void> {
  const kind = file.type.startsWith('video/') ? 'video' : file.type.startsWith('image/') ? 'image' : null
  if (!kind) throw new Error('Choose an image or a video file.')
  if (file.size > MAX_UPLOAD_BYTES) {
    throw new Error(`That file is ${(file.size / 1024 / 1024).toFixed(1)} MB; the limit is 12 MB.`)
  }
  await writeBlob(file)
  swapObjectURL(file)
  mediaKind = kind
  state = { ...state, hasCustom: true, enabled: true, revision: state.revision + 1 }
  persist(state)
  applyBackground()
}

export async function clearBackgroundImage(): Promise<void> {
  try {
    await deleteBlob()
  } finally {
    swapObjectURL(null)
    state = { ...state, hasCustom: false, revision: state.revision + 1 }
    persist(state)
    applyBackground()
  }
}

export function updateBackground(patch: Partial<AppBackground>): void {
  state = normalizeBackground({ ...state, ...patch, hasCustom: state.hasCustom })
  persist(state)
  applyBackground()
  scheduleServerSave()
}

/**
 * The framing knobs the server stores. They are a per-gateway preference, like
 * the artwork: an operator who dims the wallpaper on a laptop expects the
 * dashboard in another room to look the same.
 */
export function backgroundPrefs(): Record<string, number | boolean> {
  return {
    enabled: state.enabled,
    opacity: state.opacity,
    blur: state.blur,
    scale: state.scale,
    cardsAlpha: state.cardsAlpha,
    cardsBlur: state.cardsBlur,
    chromeAlpha: state.chromeAlpha,
    chromeBlur: state.chromeBlur,
  }
}

/** Applies framing saved on the gateway over the local copy. */
export function applyServedPrefs(raw: unknown): void {
  if (!raw || typeof raw !== 'object') return
  if (servedPrefsApplied) return
  servedPrefsApplied = true
  state = normalizeBackground({ ...state, ...(raw as Partial<AppBackground>), hasCustom: state.hasCustom })
  persist(state)
  applyBackground()
}

/**
 * Whether the gateway's framing has been adopted yet. It is applied once per
 * page load: a later settings refresh must not overwrite what the operator just
 * dragged on this device, which is why the save is debounced rather than
 * mirrored back through the same effect.
 */
let servedPrefsApplied = false

let saveTimer: ReturnType<typeof setTimeout> | null = null

/**
 * Saves the framing to the gateway shortly after the last change. A slider
 * drags through dozens of values; one write per pause is what keeps the
 * settings row from being rewritten on every pixel.
 */
function scheduleServerSave(): void {
  if (typeof window === 'undefined') return
  if (saveTimer) clearTimeout(saveTimer)
  saveTimer = setTimeout(() => {
    saveTimer = null
    void import('../api/client')
      .then(({ api }) => api.updateSettings({ appBackgroundPrefs: backgroundPrefs() }))
      .catch(() => {
        // Offline or unauthenticated: the local copy still drives this screen.
      })
  }, 500)
}
