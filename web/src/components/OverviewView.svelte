<script lang="ts">
  import Icon from '../lib/ui/Icon.svelte'
  /**
   * Overview — the console's landing summary.
   *
   * Everything here is a read of what the gateway already stores: the version
   * endpoint, today's usage window and the database statistics. No new state is
   * introduced, and no request runs while the tab is closed (the poll is torn
   * down with the component), because this box may be a 1 vCPU router.
   */
  import { onDestroy, onMount } from 'svelte'
  import { api, getAuthHeaders, type Combo, type DatabaseStats, type ProviderConnection, type ProviderNode, type SystemVersionInfo } from '../api/client'
  import Card from '../lib/ui/Card.svelte'
  import StatCard from '../lib/ui/StatCard.svelte'
  import Toggle from '../lib/ui/Toggle.svelte'
  import { fmtTokens } from '../lib/compactNumber'
  import { costIn } from '../lib/currency.svelte'
  import type { ActiveTab } from '../lib/router'

  interface Props {
    connections?: ProviderConnection[]
    providerNodes?: ProviderNode[]
    combos?: Combo[]
    onNavigate?: (tab: ActiveTab) => void
  }

  let { connections = [], providerNodes = [], combos = [], onNavigate = () => {} }: Props = $props()

  interface UsageSnapshot {
    totalRequests?: number
    totalPromptTokens?: number
    totalCompletionTokens?: number
    totalCachedTokens?: number
    totalCost?: number
    activeRequests?: unknown[]
    pending?: { count?: number; ips?: string[] }
    statusCounts?: Record<string, number>
    latency?: { avgTtftMs?: number; p50Ms?: number; p95Ms?: number; p99Ms?: number; samples?: number }
    byProvider?: Record<string, { requests?: number; cost?: number }>
  }

  let version = $state<SystemVersionInfo | null>(null)
  let usage = $state<UsageSnapshot>({})
  let dbStats = $state<DatabaseStats | null>(null)
  let failed = $state(false)
  let paused = $state(false)
  let pausing = $state(false)

  async function togglePaused(next: boolean) {
    if (pausing) return
    pausing = true
    const previous = paused
    paused = next
    try {
      const res = await api.setGatewaySwitch(next)
      paused = res.paused
    } catch {
      paused = previous
    } finally {
      pausing = false
    }
  }

  const connected = $derived(connections.filter((c) => c.isActive !== 0).length)
  const providerCount = $derived(new Set(connections.map((c) => c.provider)).size + providerNodes.length)
  // The stream carries the admission gauge directly — a request that has been
  // admitted but has not reached the tracker's active ring yet still counts as
  // in flight. Falling back to the ring length keeps the number honest on an
  // install whose stream is disconnected.
  const inFlight = $derived(usage.pending?.count ?? usage.activeRequests?.length ?? 0)
  const inFlightIPs = $derived(usage.pending?.ips?.length ?? 0)
  const requests = $derived(usage.totalRequests ?? 0)
  const errors = $derived(usage.statusCounts?.error ?? 0)
  const errorRate = $derived(requests > 0 ? Math.round((errors / requests) * 1000) / 10 : 0)
  const dbMegabytes = $derived(dbStats ? dbStats.databaseSizeBytes / 1024 / 1024 : 0)

  const providerRows = $derived(
    Object.entries(usage.byProvider ?? {})
      .map(([provider, item]) => ({ provider, requests: item.requests ?? 0, cost: item.cost ?? 0 }))
      .sort((a, b) => b.requests - a.requests)
      .slice(0, 6)
  )
  const maxProviderRequests = $derived(providerRows.reduce((max, row) => Math.max(max, row.requests), 1))

  async function load() {
    const [versionResult, usageResult, dbResult, switchResult] = await Promise.allSettled([
      api.getSystemVersion(),
      api.getUsageStats('today'),
      api.getDatabaseStats(),
      api.getGatewaySwitch(),
    ])
    if (versionResult.status === 'fulfilled') version = versionResult.value
    if (usageResult.status === 'fulfilled') usage = usageResult.value as UsageSnapshot
    if (dbResult.status === 'fulfilled') dbStats = dbResult.value
    if (switchResult.status === 'fulfilled') paused = switchResult.value.paused
    failed = [versionResult, usageResult, dbResult, switchResult].every((r) => r.status === 'rejected')
  }

  let timer: ReturnType<typeof setInterval> | null = null
  let stream: AbortController | null = null
  let reconnect: ReturnType<typeof setTimeout> | null = null
  let streamLive = $state(false)

  /**
   * The in-flight gauge is the one number on this page that is wrong the moment
   * it is printed. Polling it every five seconds meant a burst that finished in
   * two never showed up at all, so the gateway's own SSE stream feeds it: the
   * same `/api/usage/stream` the Usage page subscribes to, which pushes a
   * snapshot whenever the tracker changes.
   *
   * The slower poll stays for everything else (usage totals, version, storage),
   * because those change on a scale a stream would only add traffic for.
   */
  async function connectStream() {
    if (typeof window === 'undefined') return
    stream?.abort()
    stream = new AbortController()
    try {
      const res = await fetch('/api/usage/stream', {
        headers: getAuthHeaders(),
        signal: stream.signal,
      })
      if (!res.ok || !res.body) throw new Error(`stream ${res.status}`)
      const reader = res.body.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split('\n')
        buffer = lines.pop() ?? ''
        for (const line of lines) {
          const trimmed = line.trim()
          if (!trimmed.startsWith('data: ')) continue
          try {
            const data = JSON.parse(trimmed.slice(6))
            if (data.pending || Array.isArray(data.activeRequests)) {
              usage = {
                ...usage,
                pending: data.pending ?? usage.pending,
                activeRequests: Array.isArray(data.activeRequests) ? data.activeRequests : usage.activeRequests,
              }
              streamLive = true
            }
          } catch {
            // A frame that fails to parse is not a reason to drop the feed.
          }
        }
      }
    } catch (err) {
      if ((err as Error)?.name !== 'AbortError') streamLive = false
    } finally {
      if (!stream?.signal.aborted) {
        streamLive = false
        // The stream ends when the gateway restarts; reconnect rather than
        // leaving the gauge frozen at its last value.
        reconnect = setTimeout(() => void connectStream(), 3000)
      }
    }
  }

  onMount(() => {
    void load()
    void connectStream()
    timer = setInterval(() => void load(), 30000)
  })
  onDestroy(() => {
    if (timer) clearInterval(timer)
    if (reconnect) clearTimeout(reconnect)
    stream?.abort()
  })

  function fmtMs(ms?: number): string {
    if (!ms || ms <= 0) return '—'
    return ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`
  }
</script>

<div class="flex min-w-0 flex-col gap-3">
  {#if failed}
    <div class="rounded-[10px] border border-danger/30 bg-danger/10 px-3 py-2 text-[12px] text-danger" role="alert">
      The gateway did not answer the overview reads. It may still be starting.
    </div>
  {/if}

  <Card title="Gateway" subtitle="Runtime, capacity and stored data" padding="md">
    {#snippet icon()}
      <Icon name="space_dashboard" size={17} />
    {/snippet}
    <div class="grid min-w-0 grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-4">
      <StatCard
        label="Version"
        value={version?.currentVersion || '—'}
        detail={version?.hasUpdate ? `Update available: v${version.latestVersion}` : 'Up to date'}
        tone={version?.hasUpdate ? 'warning' : 'accent'}
      />
      <StatCard
        label="Providers"
        value={String(providerCount)}
        detail={`${connected} of ${connections.length} connections active`}
        tone="info"
      />
      <StatCard
        label="Combos"
        value={String(combos.length)}
        detail="Routing chains configured"
      />
      <StatCard
        label="In flight"
        value={String(inFlight)}
        detail={inFlight > 0
          ? `${inFlightIPs} client${inFlightIPs === 1 ? '' : 's'}${streamLive ? ' · live' : ''}`
          : streamLive
            ? 'Nothing in flight · live'
            : 'Requests being served right now'}
        tone={inFlight > 0 ? 'success' : 'accent'}
      />
    </div>
  </Card>

  <Card title="Invoke switch" subtitle="Stop every /v1 request without deleting anything" padding="md">
    {#snippet icon()}
      <Icon name="power_off" size={17} />
    {/snippet}
    <div class="flex flex-wrap items-center justify-between gap-3">
      <div class="min-w-0">
        <p class="text-[12px] font-semibold text-text-main">{paused ? 'Gateway paused' : 'Gateway accepting requests'}</p>
        <p class="mt-0.5 text-[11px] text-text-muted">
          {#if paused}
            Every client receives 503 <code class="font-code">gateway_paused</code>. Keys, connections and combos stay configured; flip it back to resume.
          {:else}
            Pausing refuses new traffic at the door; in-flight responses finish normally.
          {/if}
        </p>
      </div>
      <div class="flex items-center gap-2">
        {#if pausing}<Icon name="progress_activity" size={14} class="animate-spin text-text-muted" />{/if}
        <Toggle checked={paused} label="Pause the gateway" onChange={togglePaused} />
      </div>
    </div>
  </Card>

  <div class="grid min-w-0 grid-cols-1 gap-3 lg:grid-cols-2">
    <Card title="Traffic today" subtitle="Requests, tokens and cost since local midnight" padding="md">
      {#snippet icon()}
        <Icon name="bolt" size={17} />
      {/snippet}
      <div class="grid min-w-0 grid-cols-2 gap-2">
        <StatCard label="Requests" value={fmtTokens(requests)} detail={`${errors} failed`} />
        <StatCard
          label="Est. cost"
          value={`~${costIn(usage.totalCost ?? 0)}`}
          detail="Estimated, not billing"
          tone="warning"
          valueColor="text-warning"
        />
        <StatCard
          label="Input tokens"
          value={fmtTokens(usage.totalPromptTokens)}
          detail={`${fmtTokens(usage.totalCachedTokens)} cached`}
          tone="info"
        />
        <StatCard
          label="P95 latency"
          value={fmtMs(usage.latency?.p95Ms)}
          detail={`${usage.latency?.samples ?? 0} retained samples`}
          tone="success"
        />
      </div>
      {#if requests > 0}
        <p class="mt-2 text-[11px] text-text-muted">
          Error rate {errorRate}% · TTFT {fmtMs(usage.latency?.avgTtftMs)} · P50 {fmtMs(usage.latency?.p50Ms)} · P99 {fmtMs(usage.latency?.p99Ms)}
        </p>
      {/if}
    </Card>

    <Card title="Top providers" subtitle="By requests in today's window" padding="md">
      {#snippet icon()}
        <Icon name="dns" size={17} />
      {/snippet}
      {#if providerRows.length === 0}
        <p class="py-6 text-center text-[12px] text-text-muted">No traffic recorded today.</p>
      {:else}
        <div class="flex flex-col gap-1.5">
          {#each providerRows as row (row.provider)}
            <div class="relative overflow-hidden rounded-[9px] border border-border-subtle bg-surface-2">
              <div
                aria-hidden="true"
                class="absolute inset-y-0 left-0"
                style="width: {Math.max(2, (row.requests / maxProviderRequests) * 100)}%; background: linear-gradient(to right, color-mix(in srgb, var(--app-accent) 20%, transparent), transparent)"
              ></div>
              <div class="relative flex items-center justify-between gap-3 px-3 py-2">
                <span class="min-w-0 flex-1 truncate font-code text-[11px] font-semibold">{row.provider}</span>
                <span class="shrink-0 font-code text-[10px] tabular-nums text-text-muted">{fmtTokens(row.requests)} req</span>
                <span class="shrink-0 font-code text-[11px] font-bold tabular-nums text-warning">~{costIn(row.cost)}</span>
              </div>
            </div>
          {/each}
        </div>
      {/if}
    </Card>
  </div>

  <Card title="Storage" subtitle="SQLite database and retained rows" padding="md">
    {#snippet icon()}
      <Icon name="database" size={17} />
    {/snippet}
    <div class="grid min-w-0 grid-cols-2 gap-2 sm:grid-cols-4">
      <StatCard label="Database" value={`${dbMegabytes.toFixed(1)} MB`} detail="On disk" />
      <StatCard label="Usage rows" value={fmtTokens(dbStats?.usageHistoryCount)} detail="Ledger" />
      <StatCard label="Detail rows" value={fmtTokens(dbStats?.requestDetailsCount)} detail="Retained payloads" />
      <StatCard
        label="Reclaimable"
        value={`${((dbStats?.reclaimableBytes ?? 0) / 1024 / 1024).toFixed(1)} MB`}
        detail="After vacuum"
        tone="warning"
      />
    </div>
    <div class="mt-3 flex flex-wrap gap-2">
      <button
        type="button"
        onclick={() => onNavigate('analytics')}
        class="cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-1.5 text-[11px] font-semibold text-text-main transition-colors hover:bg-surface-3"
      >
        Open Usage
      </button>
      <button
        type="button"
        onclick={() => onNavigate('connections')}
        class="cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-1.5 text-[11px] font-semibold text-text-main transition-colors hover:bg-surface-3"
      >
        Open Providers
      </button>
      <button
        type="button"
        onclick={() => onNavigate('model-lab')}
        class="cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-1.5 text-[11px] font-semibold text-text-main transition-colors hover:bg-surface-3"
      >
        Open Model Lab
      </button>
    </div>
  </Card>
</div>
