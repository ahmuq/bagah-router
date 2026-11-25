import { PROVIDER_CATALOG } from '../../lib/providers'

export type MainTab = 'overview' | 'details'
export type PeriodPreset = '1h' | '6h' | '12h' | 'today' | '24h' | '7d' | 'month' | '30d' | '60d' | 'all'
// A custom entry is "<n>d" or "<n>h"; the server parses both, so the selector is
// not limited to the presets below.
export type Period = PeriodPreset | (string & {})
export type TableView = 'model' | 'provider' | 'account' | 'apiKey' | 'endpoint' | 'client' | 'clientIp'
export type ViewMode = 'costs' | 'tokens'

// ViewOption names one entry of a section's sub-view picker. The option carries
// its own icon so the closed control and the open list show the same mark.
export interface ViewOption {
  value: string
  label: string
  icon: string
}

export interface UsageItem {
  requests?: number
  /** Rows that did not answer ok. Absent = unknown (daily rollups written
   * before the split existed), so "% ok" hides instead of reading as 100%. */
  failedRequests?: number
  promptTokens?: number
  completionTokens?: number
  cachedTokens?: number
  cost?: number
  lastUsed?: string
  rawModel?: string
  /** Generation rate for the window, output tokens per second. Absent when no
   * request in the window measured a duration (daily rollups carry none). */
  avgTps?: number | null
  accountName?: string
  keyName?: string
  endpoint?: string
  provider?: string
  key?: string
}

export interface RecentRequestItem {
  status?: string
  model?: string
  provider?: string
  requestedModel?: string
  comboName?: string
  /** How long the request took, for completed requests only. */
  latencyMs?: number
  promptTokens?: number
  cachedTokens?: number
  completionTokens?: number
  timestamp?: string
  /** Optional aggregate the tracker attaches to some rows. */
  tokens?: number
}
export interface ActiveRequestItem {
  model?: string
  provider?: string
  account?: string
  count?: number
  /** What the client asked for: the combo name when a combo served it. */
  requestedModel?: string
  /** Set only when a combo served this request — the map animates on it. */
  comboName?: string
}


export interface RequestDetailItem {
  id?: string
  status?: string
  timestamp?: string
  startedAt?: string
  endedAt?: string
  provider?: string
  model?: string
  requestedModel?: string
  connectionId?: string
  connName?: string
  connEmail?: string
  account?: string
  apiKey?: string
  combo?: string
  protocol?: string
  cacheSource?: string
  /** Caller identity recorded with the request (masked where shown). */
  clientKey?: string
  clientIp?: string
  /** Code the client received, and how the turn was delivered. */
  httpStatus?: number
  stream?: boolean
  /** Legacy bitset: 1 request, 2 response, 4 tokens. Superseded by payload.stages. */
  capture?: number
  /** Thinking level the client asked for: low, medium, high, max, … */
  reasoningEffort?: string
  /** Terminal capture state for the frame (skipped_mode_none, captured, …). */
  payloadState?: string
  /** The model name the upstream's own response claimed, when present. */
  reportedModel?: string
  /** Capture bitmask carried by the list (1 request, 2 provider request,
   * 4 provider response, 8 client response) — the stage icons' source. */
  payloadStages?: number
  /** Caller User-Agent as recorded with the row — the client label under the key. */
  clientUserAgent?: string
  /** One-line loop-detector verdict for a row whose tool history repeated. */
  loopWarning?: string
  /** Full findings: rule, severity, message, and the tool that repeated. */
  anomalies?: Array<{
    rule?: string
    severity?: 'warning' | 'critical' | string
    message?: string
    tool?: string
    count?: number
  }>
  /** Failure classification (client_aborted, upstream_http, gateway_error, …). */
  errorKind?: string
  /** Which layer failed: client, upstream or gateway. */
  errorLayer?: string
  /** Payload capture summary: state, kept stage bitmask, expiry and signals. */
  payload?: {
    state?: string
    stages?: number
    expiresAt?: string
    signals?: { toolCalls?: number; images?: number; attachments?: number }
  }
  cost?: number
  error?: string
  latency?: {
    total?: number
    ttft?: number
    /** Gateway-side time before the first upstream dispatch. */
    resolve?: number
  }
  tokens?: {
    prompt_tokens?: number
    completion_tokens?: number
    cached_tokens?: number
    cache_read_input_tokens?: number
    cache_creation_input_tokens?: number
    // Anthropic reports the cache-write split per window; absent when the
    // upstream does not send the cache_creation object.
    cache_creation_5m_input_tokens?: number
    cache_creation_1h_input_tokens?: number
    reasoning_tokens?: number
    original_input_tokens?: number
    compressed_input_tokens?: number
    saved_tokens?: number
    saved_percent?: number
  }
  request?: {
    messages?: Array<{ role?: string; content?: unknown }>
  }
  response?: {
    content?: string
    error?: string
    status?: number
  }
  [key: string]: unknown
}

export interface StatsData {
  totalRequests?: number
  /** Failed requests in the window; totalRequests includes them. */
  totalErrors?: number
  /** Window success percentage with one decimal, or null when no request was
   * recorded in the window. */
  successRate?: number | null
  totalPromptTokens?: number
  totalCompletionTokens?: number
  totalCachedTokens?: number
  totalCost?: number
  byProvider?: Record<string, UsageItem>
  byModel?: Record<string, UsageItem>
  byAccount?: Record<string, UsageItem>
  byApiKey?: Record<string, UsageItem>
  byEndpoint?: Record<string, UsageItem>
  byClient?: Record<string, UsageItem & { label?: string }>
  byClientIp?: Record<string, UsageItem & { label?: string }>
  activeRequests?: ActiveRequestItem[]
  recentRequests?: RecentRequestItem[]
  errorProvider?: string
  pending?: unknown
  /** Retained per-request timings for the window; the routing bar reads it. */
  latency?: {
    avgTtftMs?: number
    p50Ms?: number
    p95Ms?: number
    p99Ms?: number
    samples?: number
    ttftSamples?: number
    /** Gateway-side time before the first upstream dispatch, averaged over
     * the rows that recorded it. */
    avgResolveMs?: number
    resolveSamples?: number
    /** Mean total completion time; the Usage card headline quotes it. */
    avgDurationMs?: number
  }
  /** ok/error counts for the window, from the stored status vocabulary. */
  statusCounts?: Record<string, number>
}

export const PERIODS: { value: PeriodPreset; label: string }[] = [
  { value: '1h', label: 'Last hour' },
  { value: '6h', label: 'Last 6 hours' },
  { value: '12h', label: 'Last 12 hours' },
  { value: 'today', label: 'Today' },
  { value: '24h', label: 'Last 24 hours' },
  { value: '7d', label: 'Last 7 days' },
  { value: 'month', label: 'This month' },
  { value: '30d', label: 'Last 30 days' },
  { value: '60d', label: 'Last 60 days' },
  { value: 'all', label: 'All time' },
]

const PERIOD_PATTERN = /^(\d{1,5})([dh])$/

// periodLabel names any window the server accepts, including a custom one. A
// value that is neither preset nor custom is still shown verbatim rather than
// blank, so the control can never render an empty selection.
export function periodLabel(period: Period): string {
  const preset = PERIODS.find((p) => p.value === period)
  if (preset) return preset.label
  const match = PERIOD_PATTERN.exec(period)
  if (!match) return period
  return match[2] === 'd' ? `Last ${match[1]} days` : `Last ${match[1]} hours`
}

// normalizeCustomPeriod turns free text into the <n>d / <n>h form the server
// understands. Returns null when the text is not a usable window, so the caller
// can reject the input instead of sending a period that silently means 7 days.
export function normalizeCustomPeriod(input: string): PeriodPreset | null {
  const text = input.trim().toLowerCase().replace(/^\s+/, '')
  if (!text) return null
  const match = PERIOD_PATTERN.exec(text)
  if (match && Number(match[1]) > 0) return `${Number(match[1])}${match[2]}` as PeriodPreset
  if (text === 'all') return 'all'
  if (text === 'month') return 'month'
  return null
}

export const TABLE_OPTIONS: { value: TableView; label: string }[] = [
  { value: 'model', label: 'Usage by Model' },
  { value: 'provider', label: 'Usage by Provider' },
  { value: 'account', label: 'Usage by Account' },
  { value: 'apiKey', label: 'Usage by API Key' },
  { value: 'endpoint', label: 'Usage by Endpoint' },
  // The caller side of the ledger: which client key sent the request and from
  // which address. "Client" answers "who spent this?", where byApiKey answers
  // "which upstream credential paid?".
  { value: 'client', label: 'Usage by Client' },
  { value: 'clientIp', label: 'Usage by Client IP' },
]

// providerDisplayName resolves a stored provider id to the label the dashboard
// shows. Custom compatible nodes persist under a synthetic id
// ("openai-compatible-chat-<uuid>") and the catalog carries the display name for
// everything else, so the column never renders an opaque id. Unknown ids pass
// through unchanged.
export function providerDisplayName(
  providerId?: string | null,
  nodes?: { id: string; name?: string }[]
): string {
  const id = (providerId || '').trim()
  if (!id) return 'unknown'
  const node = nodes?.find((n) => n?.id === id)
  if (node?.name) return node.name
  const cat = PROVIDER_CATALOG.find((p) => p.id === id || p.alias === id)
  return cat?.name || id
}

export function fmt(n?: number): string {
  return (n || 0).toLocaleString()
}

export function cachedTokensFor(detail: RequestDetailItem): number {
  return detail.tokens?.cached_tokens ?? detail.tokens?.cache_read_input_tokens ?? 0
}

export function timeAgo(timestamp?: string): string {
  if (!timestamp) return 'just now'
  const diff = Math.floor((Date.now() - new Date(timestamp).getTime()) / 1000)
  if (diff < 60) return `${Math.max(1, diff)}s ago`
  if (diff < 3600) return `${Math.floor(diff / 60)}m ago`
  if (diff < 86400) return `${Math.floor(diff / 3600)}h ago`
  return `${Math.floor(diff / 86400)}d ago`
}

export function formatDuration(ms?: number | null): string {
  if (ms == null || isNaN(ms)) return '—'
  if (ms < 1000) return `${ms}ms`
  return `${(ms / 1000).toFixed(1)}s`
}

export function calculateTPS(
  completionTokens?: number | null,
  durationMs?: number | null,
  ttftMs?: number | null
): string | null {
  if (!completionTokens || completionTokens <= 0 || !durationMs || durationMs <= 0) return null
  const genTimeMs = ttftMs && ttftMs > 0 && ttftMs < durationMs ? durationMs - ttftMs : durationMs
  if (genTimeMs <= 0) return null
  const tps = (completionTokens / (genTimeMs / 1000)).toFixed(1)
  return `${tps} tps`
}

export function formatLocalTimestamp(ts?: string | null, timeZone?: string): string {
  if (!ts) return '—'
  try {
    const d = new Date(ts)
    if (isNaN(d.getTime())) return ts
    // The operator's Usage timezone wins over the viewer's; an invalid zone
    // name throws, so the fallback is the browser default rather than an
    // unformatted string.
    const zone = timeZone || undefined
    try {
      const dateStr = d.toLocaleDateString(undefined, zone ? { timeZone: zone } : undefined)
      const timeStr = d.toLocaleTimeString([], {
        hour: '2-digit',
        minute: '2-digit',
        second: '2-digit',
        ...(zone ? { timeZone: zone } : {}),
      })
      return `${dateStr} ${timeStr}`
    } catch {
      // An invalid zone name throws: fall back to the browser's own zone
      // rather than returning the raw ISO string.
      const dateStr = d.toLocaleDateString()
      const timeStr = d.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit' })
      return `${dateStr} ${timeStr}`
    }
  } catch {
    return ts
  }
}
