<script lang="ts">
  import Icon from '../../lib/ui/Icon.svelte'
  import { api, getAuthHeaders, normalizeLastError, type ProviderConnection, type ProviderNode } from '../../api/client'
  import {
    USAGE_SECTION_BY_TAB,
    USAGE_SECTION_BY_VALUE,
    type ActiveTab,
    type UsageSection,
  } from '../../lib/router'
  import {
    fmt,
    periodLabel,
    timeAgo,
    type Period,
    type StatsData,
    type RequestDetailItem,
    type RecentRequestItem
  } from './types'
  import CacheAnalyticsView from '../CacheAnalyticsView.svelte'
  import CompressionAnalyticsView from '../CompressionAnalyticsView.svelte'
  import PeriodSelect from './PeriodSelect.svelte'
  import SectionMenu from './SectionMenu.svelte'
  import SummaryKpiCards from './SummaryKpiCards.svelte'
  import UsageBreakdownTable from './UsageBreakdownTable.svelte'
  import RequestDetailsTab from './RequestDetailsTab.svelte'
  import UsageChart from './UsageChart.svelte'
  import { usageBlocks, isPanelVisible } from '../../lib/usagePanel.svelte'
  import Card from '../../lib/ui/Card.svelte'
  interface Props {
    connections?: ProviderConnection[]
    providerNodes?: ProviderNode[]
    tab?: ActiveTab
    onNavigate?: (tab: ActiveTab) => void
  }

  let { connections = [], providerNodes = [], tab = 'analytics', onNavigate = () => {} }: Props = $props()

  // Cache and Compression Analytics became sections of this page (issue #200),
  // each with a tab of its own, so a reload on /dashboard/usage/cache restores
  // that section. Overview and Details share one path and keep their state
  // here instead.
  // The initial value is read once, on purpose: `tab` is the tab the router
  // resolved on mount, and re-reading it later would yank the user off a
  // section they picked after a browser-back navigation restored the old path.
  // svelte-ignore state_referenced_locally
  let section = $state<UsageSection>(USAGE_SECTION_BY_TAB[tab] ?? 'overview')
  let period = $state<Period>('today')
  let isFetching = $state(false)

  // The trend chart is the page's primary visual — Cartethyia draws it beside the
  // breakdown — so it starts expanded.
  let usageTrendOpen = $state(true)
  // The trend's metric switch lives in the panel header, and the header label
  // describes the active metric — so both the mode and the hourly fact the
  // label repeats are owned here (UsageChart reports the bucket shape back).
  let trendMode = $state<'tokens' | 'costs'>('tokens')
  let trendHourly = $state(false)
  const trendLabel = $derived(
    trendMode === 'costs'
      ? `Estimated cost per ${trendHourly ? 'hour' : 'day'}`
      : `Tokens per ${trendHourly ? 'hour' : 'day'}`
  )
  // The card headline names the window and then the buckets, so a reader never
  // has to remember which period the chart was fetched for.
  const trafficSubtitle = $derived(`${periodLabel(period)} · ${trendLabel}`)
  // The stats read and the live stream fill the Overview's data panels: KPI
  // cards, topology map, Recent Requests, the breakdown table, and Combo flow.
  // The Usage trend is not one of them — it reads its own chart endpoint, and
  // only while it is expanded — so a section that shows nothing but the trend
  // must not poll what none of its cards draw (issue #506).
  const OVERVIEW_LIVE_PANELS = [
    'overview.kpi',
    'overview.recent',
    'overview.breakdown',
  ] as const
  const overviewLive = $derived(OVERVIEW_LIVE_PANELS.some((id) => isPanelVisible(id)))

  // Choosing a section has to move the URL when that section owns one, or the
  // next reload silently drops back to Overview.
  $effect(() => {
    const desired = USAGE_SECTION_BY_VALUE[section]
    if (desired && desired !== tab) onNavigate(desired)
  })

  let stats = $state<StatsData>({})
  // Requests card: the status chips filter the rows on screen. The counts come
  // from the server's window aggregate, not from the twenty rows rendered here,
  // so a chip says how much traffic it hides.
  let recentStatus = $state<'all' | 'ok' | 'error'>('all')
  const recentRows = $derived(
    (stats.recentRequests ?? []).filter((row) => {
      if (recentStatus === 'all') return true
      const ok = row.status === 'ok' || row.status === 'success' || row.status === undefined
      return recentStatus === 'ok' ? ok : !ok
    })
  )
  const latency = $derived(stats.latency)
  const statusCounts = $derived(stats.statusCounts ?? {})
  function fmtMs(ms?: number): string {
    if (!ms || ms <= 0) return '—'
    return ms < 1000 ? `${Math.round(ms)}ms` : `${(ms / 1000).toFixed(1)}s`
  }

  // A failed stats read leaves the previous period's numbers on screen, and
  // those read as live. Since #148 the server answers 500 instead of a zeroed
  // body, so the failure arrives here as a thrown error: keep the message, and
  // let the template show the stale data as stale rather than as current.
  let statsError = $state('')
  // Combo definitions for the live map. The SSE already reports which combo a
  // request asked for (requestedModel); these supply the members it resolved
  // to, so the card can list models and providers instead of guessing.
  let detailsError = $state('')
  // Details filter: 'all' | 'ok' | 'error'. The server filters the page (a page
  // of 20 can hide every error in the window), so a change reloads from page 1.
  let detailsStatus = $state<'all' | 'ok' | 'error'>('all')

  function setDetailsStatus(next: 'all' | 'ok' | 'error') {
    if (detailsStatus === next) return
    detailsStatus = next
    loadDetails(1, period)
  }

  // mergeRecent unions an incoming SSE list with what is on screen. The SSE
  // stream carries only this process's in-memory ring, so a plain replace
  // collapses the DB-backed list (20 rows after a REST load) down to the few
  // rows seen since the last restart — the list visibly blinks and rows below
  // vanish. Union + dedupe + newest-first keeps rows the stream has not seen.
  function mergeRecent(
    prev: RecentRequestItem[] | undefined,
    next: RecentRequestItem[] | undefined,
  ): RecentRequestItem[] {
    const byKey = new Map<string, RecentRequestItem>()
    const keyOf = (r: RecentRequestItem) =>
      `${r.model}|${r.provider}|${r.promptTokens}|${r.completionTokens}|${(r.timestamp || '').slice(0, 16)}`
    for (const r of prev || []) byKey.set(keyOf(r), r)
    for (const r of next || []) byKey.set(keyOf(r), r)
    return [...byKey.values()]
      .sort((a, b) => (b.timestamp || '').localeCompare(a.timestamp || ''))
      .slice(0, 20)
  }
  // Request details tab state
  let details = $state<RequestDetailItem[]>([])
  let detailsTotal = $state(0)
  let detailsPage = $state(1)
  let detailsLoading = $state(false)
  async function loadStats(targetPeriod: Period) {
    isFetching = true
    try {
      const res = await api.getUsageStats(targetPeriod)
      if (res) {
        statsError = ''
        stats = res
      }
    } catch (err) {
      // A broken read used to arrive as a zeroed 200 and land on screen as
      // "no traffic this period". The server now answers 500, so the failure
      // has to be named here or it vanishes into the console while the
      // previous period's numbers keep being read as current.
      statsError = normalizeLastError(err) || 'Usage could not be loaded.'
      console.error('Failed to load usage stats:', err)
    } finally {
      isFetching = false
    }
  }

  async function loadDetails(page = 1, window: Period = period) {
    detailsLoading = true
    detailsError = ''
    try {
      const limit = 20
      const offset = (page - 1) * limit
      const res = await api.getRequestDetails(limit, offset, window, detailsStatus === 'all' ? '' : detailsStatus)
      if (res && Array.isArray(res.details)) {
        details = res.details
        detailsTotal = res.total || 0
        detailsPage = page
      }
    } catch (err) {
      detailsError = normalizeLastError(err) || 'Request details could not be loaded.'
      console.error('Failed to load request details:', err)
    } finally {
      detailsLoading = false
    }
  }

  // The usage and details fetches follow the Overview and Details sections.
  // The moved Cache and Compression sections load their own data, so the
  // Overview's read must not run behind them.
  $effect(() => {
    if (section === 'overview' && overviewLive) loadStats(period)
  })

  $effect(() => {
    // The paged request table is one of the panels the arrangement can hide.
    // With it hidden the section draws no rows, so the read would only cost a
    // request and the page weight of a table nobody sees (issue #506).
    if (section === 'details' && isPanelVisible('details.requests')) {
      loadDetails(detailsPage, period)
    }
  })

  // SSE real-time updates for activeRequests, recentRequests and error notifications
  $effect(() => {
    // The live stream fills the Overview's data panels and nothing else. With
    // every one of them hidden, the connection would stream numbers into a
    // page that draws none of them (issue #506).
    if (!overviewLive) return
    let isCancelled = false
    let controller: AbortController | null = null
    let reconnectTimeout: ReturnType<typeof setTimeout> | null = null

    const token = typeof localStorage !== 'undefined' ? localStorage.getItem('9router_key') || '' : ''

    const connectStream = async () => {
      if (isCancelled) return
      controller = new AbortController()

      try {
        const streamUrl = token ? `/api/usage/stream?key=${encodeURIComponent(token)}` : '/api/usage/stream'
        const res = await fetch(streamUrl, {
          headers: getAuthHeaders(),
          signal: controller.signal,
        })

        if (!res.ok) {
          throw new Error(`usage stream failed: ${res.status}`)
        }

        const reader = res.body?.getReader()
        const decoder = new TextDecoder()
        if (!reader) return

        let buffer = ''
        while (!isCancelled) {
          const { done, value } = await reader.read()
          if (done) break

          buffer += decoder.decode(value, { stream: true })
          const lines = buffer.split('\n')
          buffer = lines.pop() || ''

          for (const line of lines) {
            const trimmed = line.trim()
            if (!trimmed || trimmed.startsWith(':')) continue
            if (!trimmed.startsWith('data: ')) continue

            try {
              const data = JSON.parse(trimmed.slice(6))
              if (Array.isArray(data.recentRequests) && data.recentRequests.length > 0) {
                stats = { ...stats, recentRequests: mergeRecent(stats.recentRequests, data.recentRequests) }
              }
            } catch (err) {
              console.error('Failed to parse SSE usage stream:', err)
            }
          }
        }
      } catch (err) {
        if (!isCancelled) {
          reconnectTimeout = setTimeout(connectStream, 3000)
        }
      }
    }

    connectStream()

    // Auto-poll stats every 5s so KPI counters smoothly increment in real time
    const pollTimer = setInterval(() => {
      if (section === 'overview' && (typeof document === 'undefined' || !document.hidden)) {
        loadStats(period)
      }
    }, 5000)

    return () => {
      isCancelled = true
      if (controller) controller.abort()
      if (reconnectTimeout) clearTimeout(reconnectTimeout)
      clearInterval(pollTimer)
    }
  })
</script>

<!-- The section picker, defined once here and handed to the sections that put
     it in their own header row beside their own controls (issue #209). -->
{#snippet sectionMenu()}
  <SectionMenu {section} onSectionChange={(next) => (section = next)} />
{/snippet}

<!-- Both optional Overview panels are collapsed by default and say so with the
     same chevron the Details panels use, so a reader recognizes the affordance
     without learning a second one. -->
{#snippet panelToggle(open: boolean, label: string, onToggle: () => void)}
  <button
    type="button"
    aria-expanded={open}
    aria-label="Toggle {label}"
    onclick={onToggle}
    class="shrink-0 cursor-pointer self-start rounded-lg p-1 text-text-muted transition-colors hover:bg-surface-3 hover:text-text-main focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-500/50 sm:self-auto"
  >
    <Icon name="expand_more" size={18} class="transition-transform duration-200" style="transform: {open ? 'rotate(180deg)' : 'rotate(0deg)'}" />
  </button>
{/snippet}


<div class="flex min-w-0 flex-col gap-6 px-1 sm:px-0">
  <!-- The section picker and the window selector. Cache Analytics and
       Compression Analytics each put the picker in their own header, beside the
       controls they own (issue #209). Details shares this row's control, which
       windows the request table through ?period; the panels above it keep the
       window they label in place (lifetime is all time, Node Health is 7 days),
       so no number here changes meaning silently. -->
  {#if section === 'overview' || section === 'details'}
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
      {@render sectionMenu()}

      <PeriodSelect value={period} busy={isFetching} onChange={(next) => (period = next)} />
    </div>
  {/if}

  <!-- A failed read leaves the previous period's numbers below, so say what
       happened and mark them stale rather than let them read as current. The
       retry is the same load the refresh button already calls. -->
  {#if section === 'overview' && statsError}
    <div
      role="alert"
      class="flex flex-col gap-2 rounded-[14px] border border-red-500/30 bg-surface px-4 py-3 sm:flex-row sm:items-center sm:justify-between"
    >
      <div class="flex min-w-0 items-start gap-2">
        <Icon name="error" size={18} class="mt-px text-red-600 dark:text-red-400" />
        <div class="min-w-0">
          <p class="text-sm font-medium text-text-main">Usage could not be loaded. The figures below are from the last successful read.</p>
          <p class="mt-0.5 break-words text-[11px] text-text-muted">{statsError}</p>
        </div>
      </div>
      <button
        type="button"
        onclick={() => loadStats(period)}
        disabled={isFetching}
        class="shrink-0 self-start rounded-lg border border-border px-3 py-1.5 text-xs font-medium text-text-main transition-colors hover:bg-surface-2 focus:outline-none focus-visible:ring-2 focus-visible:ring-brand-500/50 disabled:opacity-50 sm:self-auto"
      >
        {isFetching ? 'Retrying…' : 'Retry'}
      </button>
    </div>
  {/if}

  {#if section === 'overview'}
    <!-- The panels of this section, in the arrangement Settings holds. -->
    {#each usageBlocks('overview') as block (block.key)}
      {#if block.key === 'overview.kpi'}
        <SummaryKpiCards {stats} {period} busy={isFetching} />
      {:else if block.key === 'overview.recent'}
        {@render recentRequestsCard()}
      {:else if block.key === 'overview.breakdown+overview.trend'}
        <!-- Breakdown and Traffic answer "who" and "when" for the same window,
             so they share one row the way Cartethyia draws them. -->
        <div class="grid min-w-0 grid-cols-1 items-stretch gap-3 lg:grid-cols-2">
          {@render breakdownCard()}
          {@render trafficCard()}
        </div>
      {:else if block.key === 'overview.trend'}
        {@render trafficCard()}
      {:else if block.key === 'overview.breakdown'}
        {@render breakdownCard()}
      {/if}
    {/each}
  {:else if section === 'cache'}
    <CacheAnalyticsView>
      {#snippet headerLeft()}
        {@render sectionMenu?.()}
      {/snippet}
    </CacheAnalyticsView>
  {:else if section === 'compression'}
    <CompressionAnalyticsView>
      {#snippet headerLeft()}
        {@render sectionMenu?.()}
      {/snippet}
    </CompressionAnalyticsView>
  {:else}
    <RequestDetailsTab
      {details}
      {detailsTotal}
      {detailsPage}
      {detailsLoading}
      {detailsError}
      status={detailsStatus}
      counts={stats.statusCounts ?? {}}
      onStatusChange={setDetailsStatus}
      onPageChange={loadDetails}
      onRefresh={() => loadDetails(detailsPage)}
      {providerNodes}
      {connections}
    />
  {/if}
</div>
{#snippet breakdownCard()}
  <UsageBreakdownTable {stats} />
{/snippet}

{#snippet trafficCard()}
  <Card title="Traffic" subtitle={trafficSubtitle} padding="none" class="min-w-0">
    {#snippet icon()}
      <Icon name="monitoring" size={17} />
    {/snippet}
    {#snippet action()}
      <div class="flex items-center gap-1.5">
        <div
          class="inline-flex items-center gap-0.5 rounded-[7px] border border-border-subtle bg-surface-2 p-0.5"
          role="group"
          aria-label="Chart metric"
        >
          <button
            type="button"
            onclick={() => (trendMode = 'tokens')}
            class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold transition-colors {trendMode ===
            'tokens'
              ? 'bg-accent text-accent-fg'
              : 'text-text-muted hover:text-text-main'}"
          >
            Tokens
          </button>
          <button
            type="button"
            onclick={() => (trendMode = 'costs')}
            class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold transition-colors {trendMode ===
            'costs'
              ? 'bg-accent text-accent-fg'
              : 'text-text-muted hover:text-text-main'}"
          >
            Costs
          </button>
        </div>
        {@render panelToggle(usageTrendOpen, 'Traffic', () => (usageTrendOpen = !usageTrendOpen))}
      </div>
    {/snippet}
    {#if usageTrendOpen}
      <div class="p-3">
        <UsageChart {period} bind:viewMode={trendMode} bind:hourly={trendHourly} />
      </div>
    {/if}
  </Card>
{/snippet}

{#snippet recentRequestsCard()}
  <Card
    title="Requests"
    subtitle={`Most recent first · ${stats.recentRequests?.length ?? 0} entries`}
    padding="none"
    class="min-w-0 flex flex-col overflow-hidden"
  >
    {#snippet icon()}
      <Icon name="bolt" size={17} />
    {/snippet}
    {#snippet action()}
      <div class="inline-flex items-center gap-0.5 rounded-[7px] border border-border-subtle bg-surface-2 p-0.5" role="group" aria-label="Filter requests by outcome">
        {#each [{ id: 'all', label: 'All' }, { id: 'ok', label: 'OK' }, { id: 'error', label: 'Errors' }] as option (option.id)}
          {@const count = option.id === 'all'
            ? (statusCounts.ok ?? 0) + (statusCounts.error ?? 0)
            : (statusCounts[option.id] ?? 0)}
          <button
            type="button"
            onclick={() => (recentStatus = option.id as 'all' | 'ok' | 'error')}
            class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold tabular-nums transition-colors {recentStatus ===
            option.id
              ? 'bg-accent text-accent-fg'
              : 'text-text-muted hover:text-text-main'}"
          >
            {option.label}<span class="ml-1 opacity-70">{count}</span>
          </button>
        {/each}
      </div>
    {/snippet}

    <!-- Routing latency: the window's retained timings, the same four numbers
         the reference console shows above its request table. A percentile with
         no samples prints an em dash instead of a zero that reads as instant. -->
    <div class="flex flex-wrap items-center gap-x-4 gap-y-1 border-b border-border-subtle px-3 py-2 text-[10px]">
      <span class="font-code uppercase tracking-[0.08em] text-text-subtle">Latency</span>
      {#each [
        { label: 'TTFT', value: latency?.avgTtftMs },
        { label: 'P50', value: latency?.p50Ms },
        { label: 'P95', value: latency?.p95Ms },
        { label: 'P99', value: latency?.p99Ms },
      ] as tile (tile.label)}
        <span class="inline-flex items-baseline gap-1 font-code tabular-nums">
          <span class="uppercase tracking-[0.08em] text-text-subtle">{tile.label}</span>
          <span class="font-semibold text-text-muted">{fmtMs(tile.value)}</span>
        </span>
      {/each}
      <span class="ml-auto font-code text-text-subtle">{latency?.samples ?? 0} samples</span>
    </div>

    {#if !stats.recentRequests || stats.recentRequests.length === 0}
      <div class="flex h-[440px] flex-1 items-center justify-center px-4 text-center text-[12px] text-text-muted">
        No requests recorded yet.
      </div>
    {:else if recentRows.length === 0}
      <div class="flex h-[404px] flex-1 items-center justify-center px-4 text-center text-[12px] text-text-muted">
        No {recentStatus === 'ok' ? 'successful' : 'failed'} requests in this window.
      </div>
    {:else}
      <div class="h-[440px] flex-1 overflow-y-auto">
        <table class="w-full table-fixed min-w-[280px] border-collapse text-xs">
          <colgroup>
            <col class="w-[20px]" />
            <col />
            <col class="w-[110px]" />
            <col class="w-[96px]" />
            <col class="w-[52px]" />
            <col class="w-[58px]" />
            <col class="w-[56px]" />
          </colgroup>
          <thead class="sticky top-0 z-10 bg-surface-2">
            <tr class="border-b border-border-subtle">
              <th class="py-1.5 pl-3 text-left font-semibold text-text-subtle"></th>
              <th class="py-1.5 text-left text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle">Model</th>
              <th class="py-1.5 text-left text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle">Provider</th>
              <th class="py-1.5 text-right text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle whitespace-nowrap">In / Out</th>
              <th class="py-1.5 text-right text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle whitespace-nowrap" title="Completion tokens per second">TPS</th>
              <th class="py-1.5 text-right text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle whitespace-nowrap" title="End-to-end duration">Time</th>
              <th class="py-1.5 pr-3 text-right text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle whitespace-nowrap">When</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-border/50 font-mono text-[11px]">
            {#each recentRows as req}
              <tr class="hover:bg-bg-subtle transition-colors">
                <td class="py-1.5 pl-3 align-middle">
                  <span
                    class="mx-auto block w-1.5 h-1.5 rounded-full {req.status === 'ok' || req.status === 'success'
                      ? 'bg-success'
                      : 'bg-red-500'}"
                  ></span>
                </td>
                <td class="py-1.5 pr-2 min-w-0">
                  <span class="block truncate font-mono text-[11px]" title={req.model}>{req.model}</span>
                </td>
                <td class="py-1.5 pr-2 min-w-0">
                  <span class="block truncate text-[10px] text-text-muted" title={req.provider}>{req.provider || '—'}</span>
                </td>
                <td class="py-1.5 pr-3 text-right whitespace-nowrap">
                  <span class="text-primary">{fmt(req.promptTokens)}↑</span>
                  <span class="text-success">{fmt(req.completionTokens)}↓</span>
                </td>
                <td class="py-1.5 text-right text-text-muted whitespace-nowrap text-[10px] tabular-nums">
                  {req.latencyMs && req.completionTokens
                    ? (req.completionTokens / (req.latencyMs / 1000)).toFixed(1)
                    : '—'}
                </td>
                <td class="py-1.5 text-right text-text-muted whitespace-nowrap text-[10px] tabular-nums">
                  {fmtMs(req.latencyMs)}
                </td>
                <td class="py-1.5 pr-3 text-right text-text-muted whitespace-nowrap text-[10px]">
                  {timeAgo(req.timestamp)}
                </td>
              </tr>
            {/each}
          </tbody>
        </table>
      </div>
    {/if}
  </Card>
{/snippet}
