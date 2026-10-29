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
    periodLabel,
    type ActiveRequestItem,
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
    /** IANA zone the operator set for usage windows and labels. */
    timezone?: string
    onNavigate?: (tab: ActiveTab) => void
  }

  let {
    connections = [],
    providerNodes = [],
    tab = 'analytics',
    timezone = '',
    onNavigate = () => {},
  }: Props = $props()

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
  let trendMode = $state<'tokens' | 'requests' | 'cached' | 'costs'>('tokens')
  let trendHourly = $state(false)
  const trendLabel = $derived(
    trendMode === 'costs'
      ? `Estimated cost per ${trendHourly ? 'hour' : 'day'}`
      : trendMode === 'requests'
        ? `Requests per ${trendHourly ? 'hour' : 'day'}`
        : trendMode === 'cached'
          ? `Cached tokens per ${trendHourly ? 'hour' : 'day'}`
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
  let detailsStatus = $state<string>('all')
  // Server-side sorting: the page, its total and the order all describe the
  // same query, so a sort cannot reorder only the twenty rows on screen.
  let detailsSortKey = $state('timestamp')
  let detailsSortDir = $state<'asc' | 'desc'>('desc')
  // Live stream: the Requests header shows what is being served right now.
  let activeRequests = $state<ActiveRequestItem[]>([])
  // In-flight totals from the same stream: the count the pill shows and the
  // client addresses it came from. `null` while no stream message has landed.
  let inFlight = $state<{ count: number; ips: string[] } | null>(null)
  let usageStreamLive = $state(false)

  function setDetailsStatus(next: string) {
    if (detailsStatus === next) return
    detailsStatus = next
    loadDetails(1, period)
  }

  function setDetailsSort(key: string, dir: 'asc' | 'desc') {
    detailsSortKey = key
    detailsSortDir = dir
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

  // silent skips the loading flag: the live poll refreshes in place instead
  // of flashing "Loading requests…" over a table the reader is studying. A
  // silent failure keeps the rows and only logs; the next tick retries.
  // Monotonic generation: a silent poll that started before a page/filter
  // change must not land last and pull the reader back to the old view.
  let detailsGeneration = 0
  async function loadDetails(page = 1, window: Period = period, silent = false, withTotal = false) {
    const generation = ++detailsGeneration
    if (!silent) detailsLoading = true
    if (!silent) detailsError = ''
    try {
      const limit = 20
      const offset = (page - 1) * limit
      const res = await api.getRequestDetails(
        limit,
        offset,
        window,
        detailsStatus === 'all' ? '' : detailsStatus,
        detailsSortKey,
        detailsSortDir,
        silent && !withTotal
      )
      if (generation !== detailsGeneration) return
      if (res && Array.isArray(res.details)) {
        details = res.details
        // A silent refresh omits the count and keeps the total on screen; the
        // slower counted tick (withTotal) refreshes it.
        if (!silent || withTotal) detailsTotal = res.total || 0
        detailsPage = page
        detailsError = ''
      }
    } catch (err) {
      if (generation !== detailsGeneration) return
      if (!silent) {
        detailsError = normalizeLastError(err) || 'Request details could not be loaded.'
      }
      console.error('Failed to load request details:', err)
    } finally {
      if (!silent) detailsLoading = false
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
    // request and the page weight of a table nobody sees (issue #506). The
    // Overview draws the same table under its own panel id, so the read runs
    // for whichever section is on screen.
    const wanted =
      (section === 'details' && isPanelVisible('details.requests')) ||
      (section === 'overview' && isPanelVisible('overview.recent'))
    if (wanted) loadDetails(detailsPage, period)
  })

  // Live request table, independent of the SSE effect: a Details-only
  // arrangement (every Overview panel hidden) must still update. The refresh is
  // silent, skips the COUNT(*) (count=0) and the loader's generation guard
  // prevents a stale tick from pulling the reader back a page.
  $effect(() => {
    // The same table renders under Overview (overview.recent) and Details
    // (details.requests); the earlier effect only covered Details, so the
    // Overview landing page — the default view — still needed a manual reload.
    const tableVisible = (sec: UsageSection) =>
      (sec === 'overview' && isPanelVisible('overview.recent')) ||
      (sec === 'details' && isPanelVisible('details.requests'))
    if (!tableVisible(section)) return
    let busy = false
    let tick = 0
    const id = setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) return
      if (!tableVisible(section) || busy) return
      busy = true
      tick += 1
      // Every sixth tick (30s) refreshes the total too; the 5s ticks skip the
      // unbounded COUNT(*) a large window would otherwise run every time.
      void loadDetails(detailsPage, period, true, tick % 6 === 0).finally(() => {
        busy = false
      })
      // Counts and latency describe the same window as the table. Overview
      // already polls stats on its own SSE timer.
      if (section === 'details') loadStats(period)
    }, 5000)
    return () => clearInterval(id)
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
          if (done) {
            // A clean end of stream is still a disconnect: leaving the pill
            // green would keep announcing live numbers that stopped updating.
            usageStreamLive = false
            if (!isCancelled) {
              reconnectTimeout = setTimeout(connectStream, 3000)
            }
            break
          }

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
              if (Array.isArray(data.activeRequests)) {
                activeRequests = data.activeRequests
              }
              usageStreamLive = true
              if (data.pending) {
                inFlight = {
                  count: typeof data.pending.count === 'number' ? data.pending.count : 0,
                  ips: Array.isArray(data.pending.ips) ? data.pending.ips : [],
                }
              }
            } catch (err) {
              console.error('Failed to parse SSE usage stream:', err)
            }
          }
        }
      } catch (err) {
        // The pill greys out and keeps its last value: a disconnected feed
        // must not read as a live zero.
        usageStreamLive = false
        if (!isCancelled) {
          reconnectTimeout = setTimeout(connectStream, 3000)
        }
      }
    }

    connectStream()

    // Live refresh of the KPI counters on Overview. The request table has its
    // own poll below, independent of whether the SSE effect runs at all.
    const pollTimer = setInterval(() => {
      if (typeof document !== 'undefined' && document.hidden) return
      if (section === 'overview') loadStats(period)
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
        <SummaryKpiCards {stats} {period} busy={isFetching} inFlight={inFlight ?? undefined} />
      {:else if block.key === 'overview.recent'}
        {@render requestsTable(true)}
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
    {@render requestsTable(false)}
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
          {#each [
            { value: 'requests', label: 'Requests' },
            { value: 'tokens', label: 'Tokens' },
            { value: 'cached', label: 'Cached' },
            { value: 'costs', label: 'Costs' },
          ] as metric (metric.value)}
            <button
              type="button"
              onclick={() => (trendMode = metric.value as typeof trendMode)}
              aria-pressed={trendMode === metric.value}
              class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold transition-colors {trendMode ===
              metric.value
                ? 'bg-accent text-accent-fg'
                : 'text-text-muted hover:text-text-main'}"
            >
              {metric.label}
            </button>
          {/each}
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

{#snippet requestsTable(embedded: boolean)}
  <RequestDetailsTab
    {embedded}
    {details}
    {detailsTotal}
    {detailsPage}
    {detailsLoading}
    {detailsError}
    status={detailsStatus}
    counts={stats.statusCounts ?? {}}
    latency={stats.latency}
    activeCount={activeRequests.length}
    activeModels={activeRequests.map((request) => request.model).filter((m): m is string => !!m)}
    inFlight={inFlight ?? undefined}
    streamLive={usageStreamLive}
    periodLabel={periodLabel(period)}
    {timezone}
    sortKey={detailsSortKey}
    sortDir={detailsSortDir}
    onSortChange={setDetailsSort}
    onStatusChange={setDetailsStatus}
    onPageChange={loadDetails}
    onRefresh={() => loadDetails(detailsPage)}
    pageSize={20}
    {providerNodes}
    {connections}
  />
{/snippet}
