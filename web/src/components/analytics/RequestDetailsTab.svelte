<script lang="ts">
  import Icon from '../../lib/ui/Icon.svelte'
  import { RefreshCw, X } from 'lucide-svelte'
  import Badge from '../../lib/ui/Badge.svelte'
  import Button from '../../lib/ui/Button.svelte'
  import Card from '../../lib/ui/Card.svelte'
  import ProviderArtwork from '../providers/ProviderArtwork.svelte'
  import { api, normalizeLastError, type ProviderConnection } from '../../api/client'
  import UsageDashboard from './UsageDashboard.svelte'
  import { isPanelVisible } from '../../lib/usagePanel.svelte'
  import { copyToClipboard } from '../../lib/clipboard'
  import {
    cachedTokensFor,
    calculateTPS,
    fmt,
    formatDuration,
    providerDisplayName,
    timeAgo,
    formatLocalTimestamp,
    type RequestDetailItem,
  } from './types'
  import { costIn } from '../../lib/currency.svelte'
  import { httpStatusMeta, httpStatusLabel, httpStatusChipClass, surfaceFamily } from './httpStatus'

  interface Props {
    details?: RequestDetailItem[]
    detailsTotal?: number
    detailsPage?: number
    detailsLoading?: boolean
    onPageChange: (page: number) => void
    /** Set when the read failed, so the table below is not read as current. */
    detailsError?: string
    onRefresh: () => void
    /** Custom provider nodes, so a synthetic id renders as its configured name. */
    providerNodes?: { id: string; name?: string }[]
    connections?: ProviderConnection[]
    /** Current server-side outcome filter, and the window's counts for the chips. */
    status?: string
    counts?: Record<string, number>
    onStatusChange?: (status: string) => void
    /** Rendering inside the Overview: no Details dashboard, shorter title. */
    embedded?: boolean
    /** Window latency, shown above the table. */
    latency?: {
      avgTtftMs?: number
      p50Ms?: number
      p95Ms?: number
      p99Ms?: number
      samples?: number
      avgResolveMs?: number
      resolveSamples?: number
      ttftSamples?: number
    }
    /** The window's display name, quoted in the latency tiles' tooltips. */
    periodLabel?: string
    /** IANA zone for the clock and the drawer timestamps. */
    timezone?: string
    /** Requests being served right now, from the live stream. */
    activeCount?: number
    /** Their models, shown in the pill's title. */
    activeModels?: string[]
    /** Live in-flight totals: request count and distinct client addresses. */
    inFlight?: { count?: number; ips?: string[] }
    /** True while the usage stream is connected; the pill greys out without it. */
    streamLive?: boolean
    /** Server-side sort, owned by the parent so paging and sorting agree. */
    sortKey?: string
    sortDir?: 'asc' | 'desc'
    onSortChange?: (key: string, dir: 'asc' | 'desc') => void
    /** Rows per page, owned by the loader so the pager cannot skip a page. */
    pageSize?: number
  }

  let {
    details = [],
    detailsTotal = 0,
    detailsPage = 1,
    detailsLoading = false,
    detailsError = '',
    onPageChange,
    onRefresh,
    providerNodes = [],
    connections = [],
    status = 'all',
    counts = {},
    onStatusChange = () => {},
    embedded = false,
    latency,
    periodLabel = '',
    timezone = '',
    activeCount = 0,
    activeModels = [],
    inFlight,
    streamLive = false,
    sortKey = 'timestamp',
    sortDir = 'desc',
    onSortChange = () => {},
    pageSize = 50,
  }: Props = $props()

  // Privacy switches, local to the table: the key list already masks the key
  // itself, but a provider name and an address are identifying in a screenshot
  // of a support thread.
  let maskProvider = $state(false)
  let maskIp = $state(false)

  function shownProvider(item: RequestDetailItem): string {
    if (maskProvider && item.provider) return 'Mysterious'
    return providerDisplayName(item.provider, providerNodes)
  }

  /** Masks the host part of an IPv4/IPv6 address, keeping the network visible. */
  function maskIpAddress(ip: string | undefined): string {
    if (!ip) return '—'
    if (!maskIp) return ip
    const v4 = ip.split('.')
    if (v4.length === 4) return `${v4[0]}.${v4[1]}.•••.•••`
    const v6 = ip.split(':')
    if (v6.length > 2) return `${v6[0]}:${v6[1]}:••••`
    return '••••'
  }

  function nextDirection(key: string): 'asc' | 'desc' {
    return sortKey === key && sortDir === 'desc' ? 'asc' : 'desc'
  }

  function sortMark(key: string): string {
    if (sortKey !== key) return '↕'
    return sortDir === 'asc' ? '↑' : '↓'
  }

  function fmtLatency(ms?: number): string {
    if (!ms || ms <= 0) return '—'
    return ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`
  }

  // Status chips, exactly as the reference: the full label
  // ("429 Too Many Requests · 3"), 200 pinned first, everything beyond the
  // first few codes under a "More · N" popover, each chip tone-colored by the
  // outcome family. `error` is the bucket for rows written before the code
  // was recorded, so those failures stay reachable.
  const numericCodes = $derived(Object.keys(counts).filter((code) => /^\d+$/.test(code)))
  const pinnedCode = $derived(numericCodes.includes('200') ? '200' : numericCodes[0])
  const primaryCodes = $derived(numericCodes.filter((code) => code !== pinnedCode).slice(0, 3))
  const moreCodes = $derived(numericCodes.filter((code) => code !== pinnedCode).slice(3))
  const moreTotal = $derived(moreCodes.reduce((sum, code) => sum + (counts[code] ?? 0), 0))
  let moreOpen = $state(false)

  function pickStatus(id: string) {
    moreOpen = false
    onStatusChange(id)
  }

  /** The status cell's chip: short reason word next to the code, tone by
   * family, full phrase + explainer in the title. */
  function statusChip(item: RequestDetailItem): {
    label: string
    cls: string
    title: string
    fullLabel: string
    explain: string
  } {
    const meta = httpStatusMeta(item.httpStatus, item.status)
    const code = item.httpStatus && item.httpStatus > 0 ? item.httpStatus : undefined
    const cls =
      meta.tone === 'ok'
        ? 'text-emerald-600 dark:text-emerald-400'
        : meta.tone === 'warn'
          ? 'text-amber-600 dark:text-amber-400'
          : meta.tone === 'bad'
            ? 'text-red-600 dark:text-red-400'
            : 'text-text-muted'
    const codePart = code ? `${code} ` : ''
    const kindSuffix = item.errorKind ? ` · ${item.errorLayer ?? ''} ${item.errorKind}`.trimEnd() : ''
    return {
      label: `${codePart}${meta.short}`,
      cls: `font-mono font-semibold ${cls}`,
      title: `${codePart}${meta.label} — ${meta.explain}${kindSuffix}`,
      fullLabel: `${codePart}${meta.label}`,
      explain: meta.explain,
    }
  }

  /** The drawer and the status cell share this vocabulary; `auto` reads as
   * "the client deferred the choice to the provider". */
  const EFFORT_LABELS: Record<string, string> = {
    minimal: 'Minimal',
    low: 'Low',
    medium: 'Medium',
    high: 'High',
    xhigh: 'X-High',
    max: 'Max',
    auto: 'Auto',
  }

  function clockTime(ts: string | undefined): string {
    if (!ts) return ''
    const d = new Date(ts)
    if (Number.isNaN(d.getTime())) return ts
    try {
      return d.toLocaleTimeString([], { hour12: false, timeZone: timezone || undefined })
    } catch {
      return d.toLocaleTimeString(undefined, { hour12: false })
    }
  }

  let selectedDetail = $state<RequestDetailItem | null>(null)
  let searchFilter = $state('')
  let detailLoading = $state(false)
  let detailError = $state('')
  // The captured frame: the four hop bodies, loaded alongside the detail row.
  // null = not attempted, undefined = read landed with no frame (capture off).
  let payloadFrame = $state<any | null | undefined>(null)

  /** Whether the row's payload stages bitset (new `payload.stages`, falling
   * back to the legacy `capture` bits) kept the given stage. */
  /** Which layer a failed row names, in the drawer banner's wording. */
  function errorLayerName(layer: string | undefined): string {
    switch (layer) {
      case 'client':
        return 'Client'
      case 'upstream':
        return 'Upstream'
      case 'gateway':
        return 'Gateway'
      default:
        return ''
    }
  }

  /** Short client label from a UA string: the product token when it is one the
   * gateway knows, else the leading word, else empty. */
  function agentLabel(ua: string | undefined): string {
    if (!ua) return ''
    const lower = ua.toLowerCase()
    for (const known of ['codex', 'claude', 'opencode', 'kilo', 'cursor', 'droid', 'gemini', 'goose', 'cline', 'windsurf', 'roo', 'probe']) {
      if (lower.includes(known)) return known
    }
    const first = ua.split(/[/ ]/)[0]?.trim() ?? ''
    return first.length > 18 ? first.slice(0, 18) : first
  }

  function hasStage(item: RequestDetailItem, bit: number): boolean {
    // The list carries the capture bitmask the writer recorded. The legacy
    // `capture` field used different meanings (1 request, 2 response, 4
    // tokens); painting it as four hop stages lit the wrong icons on every
    // row — a row with tokens always showed "provider response".
    const stages = item.payloadStages ?? item.payload?.stages
    if (stages == null) return false
    return (stages & bit) !== 0
  }

  // The list response carries only what the table renders — the request
  // messages and response body stay server-side until a row is opened, which
  // keeps a page at a few KB instead of a few hundred. Clicking View therefore
  // opens the modal on the summary fields and fills in the rest once the
  // by-id read lands.
  async function openDetail(item: RequestDetailItem) {
    // The payload modal is one of the panels Settings can hide; the row keeps
    // its cursor and click handler, so the guard is what stops an invisible
    // dialog from opening behind a hidden section.
    if (!isPanelVisible('details.payload')) return
    selectedDetail = item
    detailError = ''
    const id = item.id
    if (!id) {
      detailError = 'This row has no id, so its full payload cannot be loaded.'
      return
    }
    detailLoading = true
    payloadFrame = null
    try {
      const res = await api.getRequestDetail(id)
      // A newer row opened while this read was in flight wins.
      if (selectedDetail?.id === id && res?.detail) {
        selectedDetail = { ...selectedDetail, ...(res.detail as RequestDetailItem) }
      }
    } catch (err) {
      if (selectedDetail?.id === id) {
        detailError = normalizeLastError(err) || 'The full payload could not be loaded.'
      }
    } finally {
      detailLoading = false
    }
    // The frame read is independent of the detail read: a capture that is
    // still being written answers 404, and the panel explains itself.
    try {
      const res = await api.getRequestPayload(id)
      if (selectedDetail?.id === id && res?.payload) {
        payloadFrame = res.payload
      }
    } catch {
      // Only the row this read belongs to may clear the frame; a stale
      // failure used to blank the newer row that was already open.
      if (selectedDetail?.id === id) {
        payloadFrame = undefined
      }
    }
  }

  function closeDetail() {
    selectedDetail = null
    detailError = ''
    payloadFrame = null
  }

  /** The frame's bodies arrive as JSON text or already-parsed values; render
   * them uniformly as pretty text. A truncation marker renders in its own
   * panel body instead. */
  function formatFrameBody(body: unknown): string {
    if (typeof body === 'string') {
      try {
        return JSON.stringify(JSON.parse(body), null, 2)
      } catch {
        return body
      }
    }
    try {
      return JSON.stringify(body, null, 2)
    } catch {
      return String(body)
    }
  }

  function resolveAccount(item: RequestDetailItem | null | undefined): { name: string; email?: string } {
    if (!item) return { name: 'Default' }
    if (item.account) {
      if (item.account.includes('@')) {
        return { name: item.connName || item.account, email: item.account }
      }
      return { name: item.account, email: item.connEmail }
    }
    if (item.connName) return { name: item.connName, email: item.connEmail }
    if (item.connEmail) return { name: item.connEmail, email: item.connEmail }
    if (item.connectionId) {
      const conn = connections.find((c) => c.id === item.connectionId)
      if (conn?.name) return { name: conn.name, email: conn.email || undefined }
      if (conn?.email) return { name: conn.email, email: conn.email }
      return { name: item.connectionId }
    }
    return { name: 'Default' }
  }

  let displayDetails = $derived.by(() => {
    if (!searchFilter.trim()) return details
    const q = searchFilter.toLowerCase()
    return details.filter((item) => {
      const acc = resolveAccount(item).name.toLowerCase()
      const prov = (item.provider || '').toLowerCase()
      const mdl = (item.model || '').toLowerCase()
      const id = (item.id || '').toLowerCase()
      return acc.includes(q) || prov.includes(q) || mdl.includes(q) || id.includes(q)
    })
  })

  // New-row highlight: a row that appeared in the last page refresh flashes
  // the accent tint for 3s, so a live-refetched table shows what moved without
  // an operator diffing timestamps. The seed load never flashes — a first
  // page where every row lit up would read as an alarm, not as context.
  let flashIds = $state<Set<string>>(new Set())
  let knownIds = new Set<string>()
  $effect(() => {
    const ids = new Set(displayDetails.map((d) => d.id ?? ''))
    const fresh = new Set<string>()
    for (const id of ids) if (!knownIds.has(id) && id) fresh.add(id)
    const seeded = knownIds.size === 0
    knownIds = ids
    if (fresh.size > 0 && !seeded) {
      flashIds = new Set([...flashIds, ...fresh])
      const arrived = fresh
      setTimeout(() => {
        const next = new Set(flashIds)
        for (const id of arrived) next.delete(id)
        flashIds = next
      }, 3000)
    }
  })
</script>

{#if !embedded}
  <UsageDashboard />
{/if}

{#if isPanelVisible('details.requests')}
<Card padding="none" class="overflow-hidden border border-border">
  <div class="px-5 py-3 border-b border-border flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between bg-surface-2">
    <div>
      <h2 class="font-headline text-sm font-bold text-text-main">{embedded ? 'Requests' : 'Recent Request Details'}</h2>
      <p class="font-body text-xs text-text-muted">
        Most recent first · {detailsTotal.toLocaleString()} entries · open a row to inspect
      </p>
    </div>

    <div class="flex flex-wrap items-center gap-2">
      <!-- Outcome chips: the filter runs on the server, so a page of twenty
           cannot hide every error in the window. -->
      <div class="inline-flex items-center gap-0.5 rounded-[7px] border border-border-subtle bg-surface p-0.5" role="group" aria-label="Filter requests by outcome">
        <button
          type="button"
          onclick={() => pickStatus('all')}
          aria-pressed={status === 'all'}
          class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold tabular-nums transition-colors {status ===
          'all'
            ? 'bg-accent text-accent-fg'
            : 'text-text-muted hover:text-text-main'}"
        >
          All<span class="ml-1 opacity-70">{Object.values(counts).reduce((sum, n) => sum + n, 0)}</span>
        </button>
        {#if pinnedCode}
          <button
            type="button"
            onclick={() => pickStatus(pinnedCode)}
            aria-pressed={status === pinnedCode}
            class="cursor-pointer rounded-[5px] border px-2 py-0.5 text-[11px] font-semibold tabular-nums transition-colors {status ===
            pinnedCode
              ? 'bg-accent text-accent-fg border-accent'
              : httpStatusChipClass(Number(pinnedCode)) + ' hover:brightness-110'}"
          >
            {httpStatusLabel(Number(pinnedCode))}<span class="ml-1 opacity-70">{counts[pinnedCode] ?? 0}</span>
          </button>
        {/if}
        {#each primaryCodes as code (code)}
          <button
            type="button"
            onclick={() => pickStatus(code)}
            aria-pressed={status === code}
            title={httpStatusLabel(Number(code))}
            class="cursor-pointer rounded-[5px] border px-2 py-0.5 text-[11px] font-semibold tabular-nums transition-colors {status ===
            code
              ? 'bg-accent text-accent-fg border-accent'
              : httpStatusChipClass(Number(code)) + ' hover:brightness-110'}"
          >
            {httpStatusLabel(Number(code))}<span class="ml-1 opacity-70">{counts[code] ?? 0}</span>
          </button>
        {/each}
        {#if moreCodes.length > 0 || (counts.error ?? 0) > 0}
          <div class="relative">
            <button
              type="button"
              onclick={() => (moreOpen = !moreOpen)}
              aria-expanded={moreOpen}
              title="More status filters"
              class="h-full cursor-pointer rounded-[5px] border border-border-subtle px-2 py-0.5 text-[11px] font-semibold text-text-muted transition-colors hover:text-text-main"
            >
              More · {moreTotal + (counts.error ?? 0)}
            </button>
            {#if moreOpen}
              <div class="absolute right-0 top-full z-20 mt-1 min-w-[190px] rounded-[9px] border border-border bg-popover p-1 shadow-[var(--shadow-popout)]" role="menu">
                {#if moreCodes.length > 0}
                  <p class="px-2 py-1 text-[9px] uppercase tracking-wider text-text-subtle">Status codes</p>
                  {#each moreCodes as code (code)}
                    <button
                      type="button"
                      role="menuitem"
                      onclick={() => pickStatus(code)}
                      class="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[5px] px-2 py-1 text-left text-[11px] font-medium text-text-main transition-colors hover:bg-surface-3 {status ===
                      code
                        ? 'text-brand-500'
                        : ''}"
                    >
                      <span>{httpStatusLabel(Number(code))}</span>
                      <span class="tabular-nums text-text-muted">{counts[code] ?? 0}</span>
                    </button>
                  {/each}
                {/if}
                {#if (counts.error ?? 0) > 0}
                  <button
                    type="button"
                    role="menuitem"
                    onclick={() => pickStatus('error')}
                    class="flex w-full cursor-pointer items-center justify-between gap-2 rounded-[5px] px-2 py-1 text-left text-[11px] font-medium text-red-600 dark:text-red-400 transition-colors hover:bg-surface-3 {status ===
                    'error'
                      ? 'bg-surface-3'
                      : ''}"
                  >
                    <span>Legacy errors (no code)</span>
                    <span class="tabular-nums">{counts.error ?? 0}</span>
                  </button>
                {/if}
              </div>
            {/if}
          </div>
        {/if}
      </div>
      <!-- Search Filter -->
      <div class="relative">
        <Icon name="search" size={15} class="absolute left-2.5 top-1/2 -translate-y-1/2 text-text-subtle" />
        <input
          type="text"
          placeholder="Filter model, account, provider..."
          bind:value={searchFilter}
          class="w-44 sm:w-56 rounded-xl border border-border bg-surface pl-8 pr-3 py-1 text-xs text-text-main focus:outline-none focus:border-brand-500"
        />
      </div>

      <Button variant="secondary" size="sm" onclick={onRefresh} disabled={detailsLoading}>
        <RefreshCw class="w-3.5 h-3.5 mr-1 {detailsLoading ? 'animate-spin' : ''}" />
        Refresh
      </Button>

      <button
        type="button"
        onclick={() => (maskProvider = !maskProvider)}
        class="cursor-pointer rounded-[7px] border border-border-subtle px-2 py-1 text-[10px] font-semibold text-text-muted transition-colors hover:bg-surface-2 hover:text-text-main"
        title={maskProvider ? 'Show real provider names' : 'Mask provider names as Mysterious'}
      >
        {maskProvider ? 'Provider masked' : 'Mask provider'}
      </button>
      <button
        type="button"
        onclick={() => (maskIp = !maskIp)}
        class="cursor-pointer rounded-[7px] border border-border-subtle px-2 py-1 text-[10px] font-semibold text-text-muted transition-colors hover:bg-surface-2 hover:text-text-main"
        title={maskIp ? 'Show client addresses' : 'Hide client addresses'}
      >
        {maskIp ? 'IP masked' : 'Mask IP'}
      </button>

      {#if streamLive || (inFlight?.count ?? activeCount) > 0}
        {@const pillCount = inFlight?.count ?? activeCount}
        {@const pillIps = inFlight?.ips ?? []}
        <span
          class="inline-flex items-center gap-1.5 rounded-full border px-2 py-0.5 text-[10px] font-semibold {streamLive
            ? 'border-success/30 bg-success/10 text-success'
            : 'border-border-subtle bg-surface-2 text-text-muted'}"
          title="{streamLive
          ? 'Live: the usage stream is connected, so this value updates as requests land.'
          : 'Live feed disconnected — this is the last value seen.'} {activeModels.length > 0 ? ' · ' + activeModels.join(', ') : ''} {pillIps.length ? ` · from ${pillIps.length} client ${pillIps.length === 1 ? 'IP' : 'IPs'}` : ''}"
        >
          <span class="size-1.5 rounded-full {streamLive ? 'animate-pulse bg-success' : 'bg-text-subtle'}"></span>
          {pillCount} in flight{pillIps.length ? ` · ${pillIps.length}` : ''}
        </span>
      {/if}
    </div>
  </div>

  {#if latency}
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-border-subtle px-5 py-2 text-[10px]">
      <span class="font-code uppercase tracking-[0.08em] text-text-subtle">Latency</span>
      {#each [
        { label: 'Resolve', value: latency.avgResolveMs, title: 'Gateway-side time before the upstream dispatch began — routing, allowlists and account picks collectively.', samples: latency.resolveSamples },
        { label: 'TTFT', value: latency.avgTtftMs, title: 'Request arrival to the first streamed token — resolve plus the provider\'s own time-to-first-byte, averaged over rows that reported it.', samples: latency.ttftSamples },
        { label: 'P50', value: latency.p50Ms, title: 'Median total completion time across this window\'s retained requests.', samples: latency.samples },
        { label: 'P95', value: latency.p95Ms, title: '95th percentile total completion time (nearest-rank).', samples: latency.samples },
        { label: 'P99', value: latency.p99Ms, title: '99th percentile total completion time (nearest-rank).', samples: latency.samples },
      ] as tile (tile.label)}
        <span
          class="inline-flex items-baseline gap-1 font-code tabular-nums"
          title={`${tile.title} · window ${periodLabel}, ${tile.samples ?? 0} samples`}
        >
          <span class="uppercase tracking-[0.08em] text-text-subtle">{tile.label}</span>
          <span class="font-semibold text-text-muted">{fmtLatency(tile.value)}</span>
        </span>
      {/each}
      <span class="ml-auto font-code text-text-subtle">{latency.samples ?? 0} samples</span>
    </div>
  {/if}

  {#if detailsError}
    <div role="alert" class="flex items-start gap-2 border-b border-red-500/30 px-5 py-3 bg-red-500/5">
      <Icon name="error" size={18} class="mt-px text-red-600 dark:text-red-400" />
      <div class="min-w-0 flex-1">
        <p class="font-headline text-xs font-semibold text-red-600 dark:text-red-400">Failed to load request history</p>
        <p class="mt-0.5 break-words font-body text-[11px] text-text-muted">{detailsError}</p>
      </div>
    </div>
  {/if}

  {#if detailsLoading}
    <div class="p-12 text-center text-text-muted text-sm flex items-center justify-center gap-2">
      <RefreshCw class="w-4 h-4 animate-spin" />
      Loading request history...
    </div>
  {:else if displayDetails.length === 0}
    <div class="p-12 text-center text-text-muted text-sm font-body">
      {#if latency}
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-border-subtle px-5 py-2 text-[10px]">
      <span class="font-code uppercase tracking-[0.08em] text-text-subtle">Latency</span>
      {#each [
        { label: 'Resolve', value: latency.avgResolveMs, title: 'Gateway-side time before the upstream dispatch began — routing, allowlists and account picks collectively.', samples: latency.resolveSamples },
        { label: 'TTFT', value: latency.avgTtftMs, title: 'Request arrival to the first streamed token — resolve plus the provider\'s own time-to-first-byte, averaged over rows that reported it.', samples: latency.ttftSamples },
        { label: 'P50', value: latency.p50Ms, title: 'Median total completion time across this window\'s retained requests.', samples: latency.samples },
        { label: 'P95', value: latency.p95Ms, title: '95th percentile total completion time (nearest-rank).', samples: latency.samples },
        { label: 'P99', value: latency.p99Ms, title: '99th percentile total completion time (nearest-rank).', samples: latency.samples },
      ] as tile (tile.label)}
        <span
          class="inline-flex items-baseline gap-1 font-code tabular-nums"
          title={`${tile.title} · window ${periodLabel}, ${tile.samples ?? 0} samples`}
        >
          <span class="uppercase tracking-[0.08em] text-text-subtle">{tile.label}</span>
          <span class="font-semibold text-text-muted">{fmtLatency(tile.value)}</span>
        </span>
      {/each}
      <span class="ml-auto font-code text-text-subtle">{latency.samples ?? 0} samples</span>
    </div>
  {/if}

  {#if detailsError}
        Nothing to show: the read failed, so the request history is unknown.
      {:else if searchFilter}
        No requests match filter "{searchFilter}".
      {:else}
        No request details recorded yet.
      {/if}
    </div>
  {:else}
    <div class="overflow-x-auto">
      <table class="w-full text-left border-collapse text-xs font-body">
<thead class="bg-surface-2 border-b border-border text-text-muted uppercase text-[10px] font-semibold tracking-wider">
          <tr>
            {#each [
              { key: 'timestamp', label: 'Time', align: 'left' },
              { key: 'model', label: 'Provider / model', align: 'left' },
              { key: 'apiKey', label: 'API Key', align: 'left' },
              { key: 'status', label: 'Status', align: 'left' },
              { key: 'prompt', label: 'Tokens', align: 'right' },
              { key: 'tps', label: 'TPS', align: 'right' },
              { key: 'ttft', label: 'TTFT', align: 'right' },
              { key: 'duration', label: 'Done', align: 'right' },
            ] as col (col.label)}
              <th class="py-3 px-4 {col.align === 'right' ? 'text-right' : ''}">
                {#if col.key}
                  <button
                    type="button"
                    onclick={() => onSortChange(col.key, nextDirection(col.key))}
                    class="inline-flex cursor-pointer items-center gap-1 uppercase tracking-wider hover:text-text-main {col.align === 'right' ? 'justify-end' : ''}"
                  >
                    {col.label}<span class="text-[9px]">{sortMark(col.key)}</span>
                  </button>
                {:else}
                  {col.label}
                {/if}
              </th>
            {/each}
            <th class="py-3 px-4 text-right"> </th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border/60 font-code text-[11px]">
          {#each displayDetails as item}
            <tr
              class="hover:bg-surface-2 transition-colors cursor-pointer {flashIds.has(item.id ?? '') ? 'animate-[flash-row_3s_ease-out_1]' : ''}"
              onclick={() => openDetail(item)}
            >
              <!-- Time: absolute clock with an ago line, as the reference rows read -->
              <td class="py-2.5 px-4 whitespace-nowrap">
                <div class="font-mono text-[11px] text-text-main">{clockTime(item.timestamp)}</div>
                <div class="font-sans text-[9px] text-text-subtle">{timeAgo(item.timestamp)}</div>
              </td>
              <!-- Provider / model: masked display name over the model in mono -->
              <td class="py-2.5 px-4">
                <div class="flex items-center gap-1.5 max-w-[170px]">
                  {#if item.provider}
                    <ProviderArtwork
                      id={item.provider}
                      alt={item.provider}
                      class="w-3.5 h-3.5 object-contain rounded shrink-0"
                    />
                  {/if}
                  <span title={item.provider || undefined} class="truncate font-sans text-[11px] font-medium text-text-main">
                    {shownProvider(item)}
                  </span>
                </div>
                <div class="truncate max-w-[170px] font-mono text-[10px] text-text-muted" title={item.model}>{item.model}</div>
                {#if item.reportedModel && item.reportedModel !== item.model}
                  <div class="truncate max-w-[170px] font-sans text-[9px] text-text-subtle" title={`The upstream answered as "${item.reportedModel}", not "${item.model}"`}>
                    ⚙ {item.reportedModel}
                  </div>
                {/if}
              </td>
              <!-- API Key / client / IP: the credential that paid, the client name under it, the address under that -->
              <td class="py-2.5 px-4">
                <div class="flex flex-col gap-px max-w-[160px]">
                  <span class="truncate font-mono text-[10px] text-text-main" title={item.clientKey || 'local-no-key'}>
                    {item.clientKey || 'local-no-key'}
                  </span>
                  <span class="flex items-center gap-1 truncate font-sans text-[9px] text-text-subtle" title={resolveAccount(item).name}>
                    <Icon name="person" size={9} class="shrink-0" />
                    {resolveAccount(item).name}
                  </span>
                  <span class="flex items-center gap-1 truncate font-mono text-[9px] text-text-subtle">
                    <span title={item.clientIp || ''}>{maskIpAddress(item.clientIp)}</span>
                    {#if item.clientUserAgent}
                      <span class="truncate text-text-subtle" title={item.clientUserAgent}>· {agentLabel(item.clientUserAgent)}</span>
                    {/if}
                  </span>
                </div>
              </td>
              <!-- Status: delivery mode, the code chip with its explainer, the captured-stage icons, the surface family -->
              <td class="py-2.5 px-4">
                <div class="flex flex-col gap-0.5">
                  <span class="font-sans text-[9px] text-text-subtle">{item.stream ? 'streaming' : 'non-streaming'}</span>
                  {#if item.loopWarning}
                    <span
                      class="inline-flex w-fit items-center gap-1 rounded-[5px] border border-warning/40 bg-warning/10 px-1 py-px font-sans text-[9px] font-semibold text-warning"
                      title={item.loopWarning}
                    >
                      <Icon name="loop" size={9} /> loop
                    </span>
                  {/if}
                  <span class="group relative inline-flex w-fit">
                    <span tabindex="0" class={statusChip(item).cls} title={statusChip(item).title}>{statusChip(item).label}</span>
                    <span
                      class="pointer-events-none absolute left-0 top-full z-30 mt-1 hidden w-60 rounded-[9px] border border-border bg-popover p-2 text-left text-[10px] leading-relaxed text-text-muted shadow-[var(--shadow-popout)] group-hover:block group-focus-within:block"
                    >
                      <span class="block font-semibold text-text-main">{statusChip(item).fullLabel}</span>
                      <span class="block">{statusChip(item).explain}</span>
                      {#if item.errorKind}
                        <span class="mt-1 block font-code text-text-subtle">{item.errorLayer} · {item.errorKind}</span>
                      {/if}
                    </span>
                  </span>
                  {#if item.reasoningEffort && item.reasoningEffort !== 'none'}
                    <span
                      class="inline-flex w-fit items-center gap-0.5 rounded-full border border-purple-500/25 bg-purple-500/10 px-1.5 py-px text-[9px] font-semibold text-purple-500"
                      title={`Requested thinking effort: ${item.reasoningEffort}${item.reasoningEffort === 'auto' ? ' (the provider decides)' : ''}`}
                    >
                      <Icon name="psychology" size={9} />
                      {EFFORT_LABELS[item.reasoningEffort] ?? item.reasoningEffort}
                    </span>
                  {/if}
                  <span class="flex items-center gap-1 text-text-subtle" aria-label="Captured payload stages">
                    <span title="Client request captured" class={hasStage(item, 1) ? 'text-text-muted' : 'opacity-30'}>
                      <Icon name="upload" size={10} />
                    </span>
                    <span title="Provider request captured" class={hasStage(item, 2) ? 'text-text-muted' : 'opacity-30'}>
                      <Icon name="arrow_outward" size={10} />
                    </span>
                    <span title="Provider response captured" class={hasStage(item, 4) ? 'text-text-muted' : 'opacity-30'}>
                      <Icon name="arrow_downward" size={10} />
                    </span>
                    <span title="Client response captured" class={hasStage(item, 8) ? 'text-text-muted' : 'opacity-30'}>
                      <Icon name="download" size={10} />
                    </span>
                  </span>
                  <span class="font-sans text-[9px] text-text-subtle" title={`Request protocol: ${item.protocol || 'openai-chat'}`}>
                    {surfaceFamily(item.protocol)}
                  </span>
                </div>
              </td>
              <!-- Tokens: IN / OUT over cached and cost, RTK savings kept as the fork's extra -->
              <td class="py-2.5 px-4 text-right">
                <div class="flex flex-col items-end gap-px">
                  <span class="tabular-nums text-text-main">
                    <span class="text-text-subtle">↑</span> {fmt(item.tokens?.prompt_tokens)}
                    <span class="text-text-subtle">·</span>
                    <span class="text-success">↓</span> <span class="text-success">{fmt(item.tokens?.completion_tokens)}</span>
                  </span>
                  <span class="flex items-center gap-1.5 tabular-nums text-[10px]">
                    <span class="text-info">C {fmt(cachedTokensFor(item))}</span>
                    <span class="text-warning">{item.cost ? costIn(item.cost, 2) : '—'}</span>
                    {#if item.tokens?.saved_tokens}
                      <span title={`Saved ${fmt(item.tokens.saved_tokens)} tokens (RTK)`} class="rounded bg-success/15 px-1 font-semibold text-success">
                        -{item.tokens.saved_percent ?? ''}%
                      </span>
                    {/if}
                  </span>
                </div>
              </td>
              <td class="py-2.5 px-4 text-right text-text-muted tabular-nums">
                {item.latency?.total && item.tokens?.completion_tokens
                  ? `${(item.tokens.completion_tokens / (item.latency.total / 1000)).toFixed(1)}`
                  : '—'}
              </td>
              <td class="py-2.5 px-4 text-right text-text-muted">
                {item.latency?.ttft && item.latency.ttft > 0 ? formatDuration(item.latency.ttft) : '—'}
              </td>
              <td class="py-2.5 px-4 text-right font-medium text-text-main">
                {formatDuration(item.latency?.total)}
              </td>
              <td class="py-2.5 px-4 text-right">
                {#if isPanelVisible('details.payload')}
                  <button
                    type="button"
                    onclick={(e) => {
                      e.stopPropagation()
                      openDetail(item)
                    }}
                    class="text-xs text-brand-500 hover:underline font-semibold cursor-pointer"
                  >
                    View
                  </button>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    </div>

    <!-- Pagination -->
    {#if detailsTotal > pageSize}
      <div class="px-4 py-3 border-t border-border flex items-center justify-between text-xs text-text-muted bg-surface-2 font-body">
        <div>
          Showing {details.length} of {detailsTotal.toLocaleString()} requests (Page {detailsPage})
        </div>
        <div class="flex items-center gap-1.5">
          <Button
            variant="secondary"
            size="sm"
            disabled={detailsPage <= 1}
            onclick={() => onPageChange(detailsPage - 1)}
          >
            Previous
          </Button>
          <Button
            variant="secondary"
            size="sm"
            disabled={detailsPage * pageSize >= detailsTotal}
            onclick={() => onPageChange(detailsPage + 1)}
          >
            Next
          </Button>
        </div>
      </div>
    {/if}
  {/if}
</Card>
{/if}

<!-- Detail Modal (OmniRoute style) -->
{#if selectedDetail && isPanelVisible('details.payload')}
  {@const acc = resolveAccount(selectedDetail)}
  <!-- A drawer, not a centred dialog: a request is inspected against the table
       it came from, and the reference console keeps that context visible. -->
  <div
    class="fixed inset-0 z-50 bg-black/60 backdrop-blur-sm"
    role="presentation"
    onclick={(e) => {
      if (e.target === e.currentTarget) closeDetail()
    }}
  >
    <div
      class="absolute right-0 top-0 flex h-full w-full max-w-2xl flex-col overflow-hidden border-l border-border-subtle bg-popover shadow-[var(--shadow-popout)]"
      role="dialog"
      aria-modal="true"
      aria-label="Request detail"
    >
      <!-- Modal Header -->
      <div class="px-6 py-4 border-b border-border flex items-center justify-between bg-surface-2">
        <div class="flex flex-wrap items-center gap-2">
          <span
            class="w-2.5 h-2.5 rounded-full {selectedDetail.status === 'success' || selectedDetail.status === 'ok'
              ? 'bg-success'
              : 'bg-danger'}"
          ></span>
          <h3 class="font-headline text-base font-bold text-text-main">{selectedDetail.model}</h3>
          <span title={selectedDetail.provider || undefined}>
            <Badge variant="neutral" size="sm">{shownProvider(selectedDetail)}</Badge>
          </span>
          <span class="inline-flex items-center gap-1 px-2.5 py-0.5 rounded-full bg-surface border border-border text-xs font-medium text-text-main" title={acc.email ? `${acc.name} (${acc.email})` : acc.name}>
            <Icon name="person" size={13} class="text-brand-500" />
            {acc.name}
          </span>
          {#if selectedDetail.combo}
            <span class="inline-flex items-center gap-1 px-2 py-0.5 rounded-full bg-purple-500/10 border border-purple-500/20 text-[11px] font-mono font-medium text-purple-400">
              <Icon name="layers" size={12} />
              {selectedDetail.combo}
            </span>
          {/if}
        </div>
        <button
          type="button"
          onclick={closeDetail}
          class="p-1 rounded-lg text-text-muted hover:text-text-main hover:bg-surface-3 transition-colors cursor-pointer"
          aria-label="Close"
        >
          <X class="w-5 h-5" />
        </button>
      </div>

      <!-- Modal Body -->
      <div class="flex-1 overflow-y-auto p-6 space-y-4 font-body text-xs">
        {#if detailError}
          <div role="alert" class="rounded-[9px] border border-red-500/25 bg-red-500/10 px-3 py-2 text-[11px] text-red-600 dark:text-red-400">
            Could not load the full detail: {detailError}
          </div>
        {:else if detailLoading}
          <div class="text-[10px] text-text-subtle">Loading the full detail…</div>
        {/if}
        {#if selectedDetail.httpStatus && selectedDetail.httpStatus >= 400}
          <!-- The failing layer, named. A bare 502 says nothing about whether to
               look at the client, the provider or this gateway. -->
          <div role="alert" class="rounded-[9px] border border-red-500/25 bg-red-500/10 px-3 py-2 text-[11px]">
            <p class="font-semibold text-red-600 dark:text-red-400">
              {errorLayerName(selectedDetail.errorLayer) || 'Request'} · {selectedDetail.errorKind || statusChip(selectedDetail).fullLabel}
            </p>
            <p class="mt-0.5 leading-relaxed text-text-muted">{statusChip(selectedDetail).explain}</p>
          </div>
        {/if}
        <!-- Top Metrics / Execution Summary (OmniRoute style) -->
        <div class="grid grid-cols-2 sm:grid-cols-4 gap-3">
          <div class="p-3 rounded-lg bg-surface-2 border border-border">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Duration</div>
            <div class="font-code text-sm font-bold text-text-main mt-1" title={selectedDetail.latency?.total ? `${selectedDetail.latency.total}ms` : undefined}>
              {formatDuration(selectedDetail.latency?.total)}
            </div>
          </div>
          <div class="p-3 rounded-lg bg-surface-2 border border-border">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">TTFT</div>
            <div class="font-code text-sm font-bold text-text-main mt-1" title={selectedDetail.latency?.ttft ? `${selectedDetail.latency.ttft}ms` : undefined}>
              {selectedDetail.latency?.ttft && selectedDetail.latency.ttft > 0 ? formatDuration(selectedDetail.latency.ttft) : '— (non-stream)'}
            </div>
          </div>
          <div class="p-3 rounded-lg bg-surface-2 border border-border">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Speed</div>
            <div class="font-code text-sm font-bold text-emerald-500 mt-1">
              {calculateTPS(selectedDetail.tokens?.completion_tokens, selectedDetail.latency?.total, selectedDetail.latency?.ttft) || '—'}
            </div>
          </div>
          <div class="p-3 rounded-lg bg-surface-2 border border-border">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Status</div>
            <div class="font-code text-sm font-bold {selectedDetail.status === 'success' || selectedDetail.status === 'ok' ? 'text-success' : 'text-danger'} mt-1">
              {selectedDetail.status === 'success' || selectedDetail.status === 'ok' ? '200 OK' : (selectedDetail.status || 'Error')}
            </div>
          </div>
        </div>

        <!-- Token Group: Input (OmniRoute style) -->
        {#if selectedDetail.tokens}
          {@const promptTokens = selectedDetail.tokens.prompt_tokens ?? 0}
          {@const cacheRead = cachedTokensFor(selectedDetail)}
          {@const cacheWrite5m = selectedDetail.tokens.cache_creation_5m_input_tokens ?? 0}
          {@const cacheWrite1h = selectedDetail.tokens.cache_creation_1h_input_tokens ?? 0}
          {@const savedTokens = selectedDetail.tokens.saved_tokens ?? 0}
          {@const fromTokens = savedTokens > 0 ? (promptTokens + savedTokens) : promptTokens}
          {@const savedPct = fromTokens > 0 ? Math.round((savedTokens / fromTokens) * 100) : 0}
          {@const compTokens = selectedDetail.tokens.completion_tokens ?? 0}
          {@const reasoningTokens = selectedDetail.tokens.reasoning_tokens ?? 0}

          <div class="p-3.5 rounded-xl bg-surface-2/60 border border-border space-y-1.5">
            <div class="text-[10px] text-text-muted uppercase font-bold tracking-wider">
              Input
            </div>
            <div class="flex flex-wrap items-center gap-1.5 font-code">
              <span class="px-2 py-0.5 rounded bg-blue-500/20 text-blue-700 dark:text-blue-300 text-xs font-bold">
                Total In: {fmt(promptTokens)}
              </span>
              {#if cacheRead > 0}
                <span class="px-2 py-0.5 rounded bg-cyan-500/20 text-cyan-700 dark:text-cyan-300 text-xs font-bold">
                  Cache Read: {fmt(cacheRead)}
                  {#if promptTokens > 0}
                    <span class="font-normal opacity-85 font-sans text-[11px]">({Math.min(100, Math.round((cacheRead / promptTokens) * 100))}%)</span>
                  {/if}
                </span>
              {/if}
              <span class="px-2 py-0.5 rounded bg-surface-3 text-text-muted text-xs">
                Cache Write: {selectedDetail.tokens.cache_creation_input_tokens ? fmt(selectedDetail.tokens.cache_creation_input_tokens) : 'N/A'}
                {#if cacheWrite5m > 0 || cacheWrite1h > 0}
                  <span class="font-normal opacity-85 font-sans text-[11px]">
                    (5m: {fmt(cacheWrite5m)} &middot; 1h: {fmt(cacheWrite1h)})
                  </span>
                {/if}
              </span>
              {#if savedTokens > 0}
                <span class="px-2 py-0.5 rounded bg-purple-500/20 text-purple-700 dark:text-purple-300 text-xs font-bold">
                  Compressed: {fmt(fromTokens)} &rarr; {fmt(promptTokens)} ({savedPct}% saved)
                </span>
              {/if}
            </div>
          </div>

          <!-- Token Group: Output (OmniRoute style) -->
          <div class="p-3.5 rounded-xl bg-surface-2/60 border border-border space-y-1.5">
            <div class="text-[10px] text-text-muted uppercase font-bold tracking-wider">
              Output
            </div>
            <div class="flex flex-wrap items-center gap-1.5 font-code">
              <span class="px-2 py-0.5 rounded bg-emerald-500/20 text-emerald-700 dark:text-emerald-400 text-xs font-bold">
                Total Out: {fmt(compTokens)}
              </span>
              {#if reasoningTokens > 0}
                <span class="px-2 py-0.5 rounded bg-amber-500/20 text-amber-700 dark:text-amber-300 text-xs font-bold">
                  Reasoning: {fmt(reasoningTokens)}
                </span>
              {/if}
            </div>
          </div>
        {/if}

        <!-- Routing & Account Details (OmniRoute style) -->
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-3 gap-3 pt-1">
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Started At</div>
            <div class="font-code text-xs text-text-main font-medium">
              {formatLocalTimestamp(selectedDetail.startedAt || selectedDetail.timestamp, timezone)}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Ended At</div>
            <div class="font-code text-xs text-text-main font-medium">
              {formatLocalTimestamp(selectedDetail.endedAt, timezone)}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Requested Model</div>
            <div class="font-code text-xs text-text-main break-all font-medium">
              {selectedDetail.requestedModel || selectedDetail.model}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Req Protocol</div>
            <div class="font-code text-xs text-text-main font-medium">
              {selectedDetail.protocol || 'OpenAI-Chat'}
            </div>
          </div>
          {#if selectedDetail.reasoningEffort}
            <div class="p-3 rounded-xl bg-purple-500/5 border border-purple-500/20 space-y-1">
              <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Thinking</div>
              <div class="font-code text-xs font-medium text-purple-500 capitalize">
                {selectedDetail.reasoningEffort}{selectedDetail.reasoningEffort === 'auto' ? ' (provider decides)' : ''}
              </div>
            </div>
          {/if}
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Cache Source</div>
            <div class="font-code text-xs text-cyan-400 font-medium">
              {selectedDetail.cacheSource || (cachedTokensFor(selectedDetail) > 0 ? 'Upstream (Provider)' : 'None')}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Account</div>
            <div class="flex items-center justify-between gap-1">
              <div class="font-code text-xs text-text-main break-all font-medium" title={acc.name}>
                {acc.name}
              </div>
              <button
                type="button"
                onclick={() => copyToClipboard(acc.name)}
                class="text-text-subtle hover:text-text-main p-0.5 rounded hover:bg-surface-3 transition-colors shrink-0"
                title="Copy Account"
              >
                <Icon name="content_copy" size={13} />
              </button>
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">API Key</div>
            <div class="font-code text-xs text-text-main break-all font-mono" title={selectedDetail.apiKey || 'Default'}>
              {selectedDetail.apiKey || 'Default'}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Client key</div>
            <div class="font-code text-xs text-text-main break-all font-mono" title={selectedDetail.clientKey || 'local-no-key'}>
              {selectedDetail.clientKey || 'local-no-key'}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Client IP</div>
            <div class="font-code text-xs text-text-main font-mono" title={selectedDetail.clientIp || 'No address'}>
              {maskIpAddress(selectedDetail.clientIp)}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Combo</div>
            <div class="font-code text-xs text-purple-400 font-mono font-medium">
              {selectedDetail.combo || 'Direct (None)'}
            </div>
          </div>
          <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1">
            <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Est. Cost</div>
            <div class="font-code text-xs text-emerald-500 font-bold">
              {costIn(selectedDetail.cost ?? 0, 4)}
            </div>
          </div>
          {#if selectedDetail.id}
            <div class="p-3 rounded-xl bg-surface-2 border border-border space-y-1 col-span-1 sm:col-span-2 lg:col-span-3">
              <div class="text-text-muted text-[10px] uppercase font-bold tracking-wider">Request ID</div>
              <div class="font-code text-xs text-text-muted flex items-center justify-between gap-2" title={selectedDetail.id}>
                <span class="break-all select-all">{selectedDetail.id}</span>
                <button
                  type="button"
                  onclick={() => copyToClipboard(selectedDetail?.id || '')}
                  class="text-text-subtle hover:text-text-main p-0.5 rounded hover:bg-surface-3 transition-colors shrink-0"
                  title="Copy Request ID"
                >
                  <Icon name="content_copy" size={14} />
                </button>
              </div>
            </div>
          {/if}
        </div>
        <!-- Flow and Detail: the hop as four nodes, read left to right. The
             reference lays it out this way because a request failure has a
             layer — client, gateway, upstream, response — and the node that
             looks wrong names the layer to investigate. -->
        <div class="space-y-2 pt-2 border-t border-border/60">
          <div class="flex items-center justify-between gap-2">
            <span class="font-semibold text-text-main uppercase text-[10px] tracking-wider">Flow and detail</span>
            <a
              href={`/api/usage/request-details/${encodeURIComponent(selectedDetail.id ?? '')}/payload/download`}
              download
              class="inline-flex items-center gap-1 rounded-[6px] border border-border-subtle bg-surface-2 px-2 py-0.5 text-[10px] font-semibold text-text-muted no-underline transition-colors hover:text-text-main"
              title="Download the captured payload (or the stored detail when capture had no frame)"
            >
              <Icon name="download" size={11} /> Download telemetry
            </a>
          </div>
          <div class="grid grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
            <div class="space-y-1 rounded-xl border border-border bg-surface-2 p-2.5">
              <div class="flex items-center gap-1 text-[9px] font-bold uppercase tracking-wider text-text-subtle">
                <Icon name="upload" size={11} /> Client request in
              </div>
              <p class="truncate font-code text-[10px] text-text-main" title={selectedDetail.clientIp || ''}>
                {maskIpAddress(selectedDetail.clientIp) || '—'}
              </p>
              <p class="truncate font-code text-[9px] text-text-muted" title={selectedDetail.clientKey || ''}>
                {selectedDetail.clientKey || 'no client key'}
              </p>
              <p class="truncate font-code text-[9px] text-text-subtle" title={selectedDetail.clientUserAgent || ''}>
                {agentLabel(selectedDetail.clientUserAgent) || 'agent unknown'}
              </p>
              <p class="truncate font-sans text-[9px] text-text-subtle">
                {surfaceFamily(selectedDetail.protocol)} · {selectedDetail.stream ? 'streaming' : 'non-streaming'}
              </p>
            </div>
            <div class="space-y-1 rounded-xl border border-border bg-surface-2 p-2.5">
              <div class="flex items-center gap-1 text-[9px] font-bold uppercase tracking-wider text-text-subtle">
                <Icon name="settings" size={11} /> Gateway
              </div>
              <p class="font-code text-[10px] text-text-main">{fmtLatency(selectedDetail.latency?.total)} total</p>
              <p class="font-code text-[9px] text-text-muted">TTFT {fmtLatency(selectedDetail.latency?.ttft)} · resolve {fmtLatency(selectedDetail.latency?.resolve)}</p>
              <p class="font-code text-[9px] text-text-subtle">
                {selectedDetail.latency?.total && selectedDetail.tokens?.completion_tokens
                  ? `${(selectedDetail.tokens.completion_tokens / (selectedDetail.latency.total / 1000)).toFixed(1)} tok/s`
                  : '— tok/s'} · cache {fmt(cachedTokensFor(selectedDetail))}
              </p>
            </div>
            <div class="space-y-1 rounded-xl border border-border bg-surface-2 p-2.5">
              <div class="flex items-center gap-1 text-[9px] font-bold uppercase tracking-wider text-text-subtle">
                <Icon name="arrow_outward" size={11} /> Upstream · {selectedDetail.provider || '—'}
              </div>
              <p class="truncate font-code text-[10px] text-text-main" title={resolveAccount(selectedDetail).name}>
                {resolveAccount(selectedDetail).name || '—'}
              </p>
              <p class="truncate font-code text-[9px] text-text-muted" title={selectedDetail.model}>{selectedDetail.model || '—'}</p>
              <p class="truncate font-code text-[9px] text-text-subtle" title={selectedDetail.apiKey || ''}>
                {selectedDetail.apiKey || 'upstream key n/a'}{selectedDetail.reportedModel && selectedDetail.reportedModel !== selectedDetail.model ? ` · answers as ${selectedDetail.reportedModel}` : ''}
              </p>
            </div>
            <div class="space-y-1 rounded-xl border border-border bg-surface-2 p-2.5">
              <div class="flex items-center gap-1 text-[9px] font-bold uppercase tracking-wider text-text-subtle">
                <Icon name="download" size={11} /> Response out
              </div>
              <p class="font-code text-[10px] {statusChip(selectedDetail).cls}" title={statusChip(selectedDetail).title}>
                {statusChip(selectedDetail).label}
              </p>
              <p class="font-code text-[9px] text-text-muted">
                {fmt((selectedDetail.tokens?.prompt_tokens ?? 0) + (selectedDetail.tokens?.completion_tokens ?? 0))} tokens
              </p>
              <p class="font-code text-[9px] text-text-subtle">{costIn(selectedDetail.cost ?? 0, 4)}</p>
            </div>
          </div>
        </div>

        {#if selectedDetail.anomalies?.length}
          <div class="space-y-2 pt-2 border-t border-border/60">
            <span class="font-semibold text-text-main uppercase text-[10px] tracking-wider">Detected anomalies</span>
            <div class="flex flex-col gap-1.5">
              {#each selectedDetail.anomalies as finding, index (index)}
                <div
                  class="flex items-start gap-2 rounded-xl border px-2.5 py-1.5 {finding.severity === 'critical'
                    ? 'border-danger/40 bg-danger/10'
                    : 'border-warning/40 bg-warning/10'}"
                >
                  <Icon
                    name={finding.severity === 'critical' ? 'error' : 'warning'}
                    size={12}
                    class="mt-px shrink-0 {finding.severity === 'critical' ? 'text-danger' : 'text-warning'}"
                  />
                  <div class="min-w-0 flex-1">
                    <p class="text-[11px] leading-snug text-text-main">{finding.message}</p>
                    <p class="font-code text-[9px] text-text-subtle">
                      {finding.rule}{finding.tool ? ` · ${finding.tool}` : ''}{finding.count ? ` · ${finding.count}×` : ''}
                    </p>
                  </div>
                </div>
              {/each}
            </div>
          </div>
        {/if}

        <!-- Session signals: three counters, zeros included, so an empty grid
             reads as "no tools/images/attachments" rather than "not measured". -->
        <div class="space-y-2 pt-2 border-t border-border/60">
          <span class="font-semibold text-text-main uppercase text-[10px] tracking-wider">Session signals</span>
          <div class="grid grid-cols-3 gap-2">
            <div class="rounded-xl border border-border bg-surface-2 p-2.5">
              <p class="font-code text-[15px] font-bold tabular-nums text-text-main">{selectedDetail.payload?.signals?.toolCalls ?? 0}</p>
              <p class="text-[9px] uppercase tracking-wider text-text-subtle">Tool calls</p>
            </div>
            <div class="rounded-xl border border-border bg-surface-2 p-2.5">
              <p class="font-code text-[15px] font-bold tabular-nums text-text-main">{selectedDetail.payload?.signals?.images ?? 0}</p>
              <p class="text-[9px] uppercase tracking-wider text-text-subtle">Images</p>
            </div>
            <div class="rounded-xl border border-border bg-surface-2 p-2.5">
              <p class="font-code text-[15px] font-bold tabular-nums text-text-main">{selectedDetail.payload?.signals?.attachments ?? 0}</p>
              <p class="text-[9px] uppercase tracking-wider text-text-subtle">Attachments</p>
            </div>
          </div>
        </div>

        <!-- Captured payload frames: the four hops, in dispatch order. A panel
             that says "No payload captured" is capture knowing the stage did
             not run; a panel that never renders means the frame itself is
             gone (capture off, or already past its retention window). -->
        <div class="space-y-2 pt-2 border-t border-border/60">
          <div class="flex items-center justify-between text-xs text-text-muted">
            <span class="font-semibold text-text-main uppercase text-[10px] tracking-wider">Captured payloads</span>
            {#if selectedDetail.payload?.state}
              <span class="font-code text-[10px] text-text-subtle" title="Capture state recorded with the row">
                {selectedDetail.payload.state}
              </span>
            {/if}
          </div>
          {#if payloadFrame === null}
            {#if selectedDetail.payload?.state && selectedDetail.payload.state !== 'skipped_mode_none'}
              <div class="p-2.5 rounded-lg bg-surface-2 border border-border-subtle font-body text-[11px] text-text-muted">
                Frame is being written — open the row again in a moment.
              </div>
            {/if}
          {:else if payloadFrame === undefined}
            <div class="p-2.5 rounded-lg bg-surface-2 border border-border-subtle font-body text-[11px] text-text-muted">
              {#if selectedDetail.payloadState === 'skipped_mode_none'}
                No payload captured: payload capture is off (Settings → Payload capture).
              {:else}
                No payload frame for this row: capture was off, or the frame has passed its retention window.
              {/if}
            </div>
          {:else}
            {#each [
              { key: 'request_body', title: '1. Client Request (Input)', icon: 'upload' },
              { key: 'provider_request_body', title: '2. Provider Request (Translated)', icon: 'arrow_outward' },
              { key: 'provider_response_body', title: '3. Provider Response (Raw)', icon: 'arrow_downward' },
              { key: 'client_response_body', title: '4. Client Response (Final)', icon: 'download' },
            ] as panel (panel.key)}
              {@const body = payloadFrame[panel.key]}
              <details class="group rounded-lg border border-border-subtle bg-surface-2/60">
                <summary class="flex cursor-pointer items-center justify-between gap-2 px-3 py-2 text-[11px] font-semibold text-text-main select-none">
                  <span class="flex items-center gap-1.5">
                    <Icon name={panel.icon} size={12} class="text-text-muted" />
                    {panel.title}
                  </span>
                  <span class="flex items-center gap-2">
                    <span class="font-code text-[10px] font-normal text-text-subtle">
                      {body === null ? 'empty' : `${(typeof body === 'string' ? body.length : JSON.stringify(body ?? {}).length).toLocaleString()} bytes`}
                    </span>
                    {#if body != null && !body._truncated}
                      <button
                        type="button"
                        onclick={(e) => {
                          e.preventDefault()
                          e.stopPropagation()
                          copyToClipboard(formatFrameBody(body))
                        }}
                        class="rounded p-0.5 text-text-subtle transition-colors hover:bg-surface-3 hover:text-text-main"
                        title="Copy this panel"
                        aria-label={`Copy ${panel.title}`}
                      >
                        <Icon name="content_copy" size={12} />
                      </button>
                    {/if}
                  </span>
                </summary>
                {#if body == null}
                  <div class="px-3 pb-2.5 font-body text-[10px] text-text-subtle">
                    No payload captured for this stage.
                  </div>
                {:else if body._truncated}
                  <div class="px-3 pb-2.5 font-body text-[10px] text-amber-500">
                    Truncated by the capture cap — original size {(body._original_bytes ?? 0).toLocaleString()} bytes. Raise the capture depth to keep more.
                  </div>
                {:else}
                  <pre class="mx-3 mb-2.5 max-h-56 overflow-auto whitespace-pre-wrap break-all font-code text-[10px] text-text-main">{formatFrameBody(body)}</pre>
                {/if}
              </details>
            {/each}
          {/if}
        </div>

        </div>

      <!-- Modal Footer -->
      <div class="px-6 py-3 border-t border-border bg-surface-2 flex justify-end">
        <Button variant="secondary" size="sm" onclick={closeDetail}>
          Close
        </Button>
      </div>
    </div>
  </div>
{/if}
