// HTTP status vocabulary for the usage requests card — the port of
// Cartethyia's http-status.ts. A chip shows the code plus a short reason word
// ("429 RATE"), the title carries the full phrase, and the tone follows the
// outcome family rather than the exact number.

export interface HttpStatusMeta {
  /** Short chip suffix: OK / ABORT / RATE / … */
  short: string
  /** Full reason phrase for the tooltip. */
  label: string
  /** One-line explainer for the hover popover. */
  explain: string
  tone: 'ok' | 'warn' | 'bad' | 'muted'
}

const REGISTRY: Record<number, Omit<HttpStatusMeta, 'short' | 'tone'>> = {
  200: { label: 'OK', explain: 'The turn completed normally.' },
  201: { label: 'Created', explain: 'The turn completed and created a resource.' },
  400: { label: 'Bad Request', explain: 'The request body did not parse — a client bug, not a gateway error.' },
  401: { label: 'Unauthorized', explain: 'The API key was missing, inactive, or wrong.' },
  403: { label: 'Forbidden', explain: 'The key is valid but not allowed to call this model.' },
  404: { label: 'Not Found', explain: 'No provider serves this model right now.' },
  408: { label: 'Request Timeout', explain: 'The client gave up before the upstream answered.' },
  413: { label: 'Payload Too Large', explain: 'The conversation exceeded the request size limit.' },
  422: { label: 'Unprocessable', explain: 'The body parsed but was rejected by the provider contract.' },
  429: { label: 'Too Many Requests', explain: 'Rate limit or quota — try again after the backoff the provider named.' },
  499: { label: 'Client Closed', explain: 'The client aborted the request — not a gateway error.' },
  500: { label: 'Server Error', explain: 'The gateway failed while serving the turn.' },
  502: { label: 'Bad Gateway', explain: 'The upstream answered with something unusable.' },
  503: { label: 'Service Unavailable', explain: 'The gateway is paused or no provider is healthy.' },
  504: { label: 'Gateway Timeout', explain: 'The upstream never answered in time.' },
}

/** Legacy pre-httpStatus rows: the status column said "error" with no code. */
export const LEGACY_ERROR_META: HttpStatusMeta = {
  short: 'ERR',
  label: 'Error',
  explain: 'The turn failed; this row was written before HTTP codes were recorded.',
  tone: 'bad',
}

function classify(code: number, meta?: Omit<HttpStatusMeta, 'short' | 'tone'>): HttpStatusMeta {
  const tone: HttpStatusMeta['tone'] = code < 300 ? 'ok' : code === 499 || code === 408 ? 'warn' : code >= 400 ? 'bad' : 'muted'
  if (meta) return { short: shortFor(code, meta.label), label: meta.label, explain: meta.explain, tone }
  return {
    short: shortFor(code, ''),
    label: `HTTP ${code}`,
    explain: `The client received HTTP ${code}.`,
    tone,
  }
}

/** The chip's reason word — shortened until it reads at 10px: RATE, not
 * "Too Many Requests". */
function shortFor(code: number, label: string): string {
  switch (code) {
    case 200:
      return 'OK'
    case 400:
      return 'BAD'
    case 401:
      return 'AUTH'
    case 403:
      return 'FORBID'
    case 404:
      return 'MISS'
    case 408:
      return 'TIMEOUT'
    case 413:
      return 'SIZE'
    case 422:
      return 'INVALID'
    case 429:
      return 'RATE'
    case 499:
      return 'ABORT'
    case 500:
      return 'ERR'
    case 502:
      return 'GATE'
    case 503:
      return 'PAUSE'
    case 504:
      return 'GATE-T'
    default:
      return label ? label.split(' ')[0].toUpperCase() : String(code)
  }
}

const cache = new Map<number, HttpStatusMeta>()

/** Meta for one code. Unknown codes classify by family so a provider that
 * answers 531 still colors itself red and reads "HTTP 531". */
export function httpStatusMeta(code: number | undefined, status?: string): HttpStatusMeta {
  if (!code || code <= 0) {
    if (status && status !== 'success' && status !== 'ok') return LEGACY_ERROR_META
    return { short: 'OK', label: 'OK', explain: 'The turn completed normally.', tone: 'ok' }
  }
  const hit = cache.get(code)
  if (hit) return hit
  const meta = classify(code, REGISTRY[code])
  cache.set(code, meta)
  return meta
}

/** Full chip label for the filter row: "429 Too Many Requests". */
export function httpStatusLabel(code: number): string {
  const meta = REGISTRY[code]
  return meta ? `${code} ${meta.label}` : String(code)
}

/** Tone for a filter chip: 200 green, 499/408 amber, everything ≥400 red. */
export function httpStatusChipClass(code: number | 'error'): string {
  if (code === 'error') return 'border-red-500/40 bg-red-500/10 text-red-700 dark:text-red-400'
  const meta = httpStatusMeta(code)
  switch (meta.tone) {
    case 'ok':
      return 'border-emerald-500/40 bg-emerald-500/10 text-emerald-700 dark:text-emerald-400'
    case 'warn':
      return 'border-amber-500/40 bg-amber-500/10 text-amber-800 dark:text-amber-400'
    default:
      return 'border-red-500/40 bg-red-500/10 text-red-700 dark:text-red-400'
  }
}

/** The surface family a row belongs to, from the recorded request protocol. */
export function surfaceFamily(protocol: string | undefined): string {
  const p = (protocol || '').toLowerCase()
  if (p.includes('claude') || p.includes('anthropic') || p.includes('messages')) return 'Anthropic Messages'
  if (p.includes('responses')) return 'OpenAI Responses'
  if (p.includes('image')) return 'OpenAI Images'
  if (p.includes('video')) return 'OpenAI Videos'
  if (p.includes('audio')) return 'OpenAudio Audio'
  if (p.includes('embedding')) return 'OpenAI Embeddings'
  return 'OpenAI Completions'
}
