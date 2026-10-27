<script lang="ts">
  import Icon from '../../lib/ui/Icon.svelte'
  import { fmtTokens } from '../../lib/compactNumber'
  import { costIn } from '../../lib/currency.svelte'
  import Card from '../../lib/ui/Card.svelte'
  import StatCard from '../../lib/ui/StatCard.svelte'
  import { periodLabel, type Period, type StatsData } from './types'

  let {
    stats = {},
    period = '7d',
    busy = false,
    inFlight,
  }: {
    stats?: StatsData
    period?: Period
    busy?: boolean
    /** Live in-flight totals, so the Requests tile says what is happening now
     * instead of only what this window recorded. */
    inFlight?: { count?: number; ips?: string[] }
  } = $props()

  const requests = $derived(stats.totalRequests ?? 0)
  const promptTokens = $derived(stats.totalPromptTokens ?? 0)
  const cachedTokens = $derived(stats.totalCachedTokens ?? 0)
  // Share of the prompt the cache served, not of all tokens: a cached token is a
  // prompt token that did not have to be re-sent. A window with no prompt tokens
  // has no rate to report, and `—` says that instead of a fabricated 0%.
  const cacheHitRate = $derived(
    promptTokens > 0 ? Math.round((cachedTokens / promptTokens) * 1000) / 10 : null
  )

  // The card's headline repeats what the window and the totals mean together,
  // so the numbers below never need a reader to remember which period they were
  // fetched for.
  function fmtDuration(ms: number): string {
    if (!Number.isFinite(ms) || ms <= 0) return '—'
    return ms >= 1000 ? `${(ms / 1000).toFixed(1)}s` : `${Math.round(ms)}ms`
  }

  // The headline repeats what the window and the totals mean together — window,
  // calls, tokens, average completion time — so the tiles below never need a
  // reader to remember which period they were fetched for.
  const headline = $derived(
    [
      periodLabel(period),
      `${fmtTokens(requests)} calls`,
      `${fmtTokens((stats.totalPromptTokens ?? 0) + (stats.totalCompletionTokens ?? 0))} tokens`,
      stats.latency?.avgDurationMs ? `avg ${fmtDuration(stats.latency.avgDurationMs)}` : '',
      busy ? 'updating…' : '',
    ]
      .filter(Boolean)
      .join(' · ')
  )

  const requestsDetail = $derived.by(() => {
    const count = inFlight?.count ?? 0
    const ips = inFlight?.ips?.length ?? 0
    if (count <= 0) return 'Gateway calls in this window'
    return `${fmtTokens(count)} in flight from ${ips} IP${ips === 1 ? '' : 's'}`
  })
</script>

<Card title="Usage" subtitle={headline} padding="md" class="min-w-0">
  {#snippet icon()}
    <Icon name="analytics" size={17} />
  {/snippet}

  <div class="grid min-w-0 grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-5">
    <StatCard
      label="Requests"
      value={fmtTokens(requests)}
      detail={requestsDetail}
      title={String(requests)}
    />
    <StatCard
      label="Input tokens"
      value={fmtTokens(promptTokens)}
      detail="Prompt tokens"
      tone="info"
      title={String(promptTokens)}
    />
    <StatCard
      label="Cached tokens"
      value={fmtTokens(cachedTokens)}
      detail={cacheHitRate === null ? 'Cache hit rate' : `${cacheHitRate}% cache hit rate`}
      tone="info"
      title={String(cachedTokens)}
    />
    <StatCard
      label="Output tokens"
      value={fmtTokens(stats.totalCompletionTokens)}
      detail="Completion tokens"
      tone="success"
      title={String(stats.totalCompletionTokens ?? 0)}
    />
    <StatCard
      label="Est. cost"
      value={`~${costIn(stats.totalCost ?? 0)}`}
      detail="Estimated, not billing"
      tone="warning"
      valueColor="text-warning"
    />
  </div>
</Card>
