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
  }: { stats?: StatsData; period?: Period; busy?: boolean } = $props()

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
  const headline = $derived(
    [periodLabel(period), `${fmtTokens(requests)} requests`, busy ? 'updating…' : '']
      .filter(Boolean)
      .join(' · ')
  )
</script>

<Card title="Usage" subtitle={headline} padding="md" class="min-w-0">
  {#snippet icon()}
    <Icon name="analytics" size={17} />
  {/snippet}

  <div class="grid min-w-0 grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-5">
    <StatCard
      label="Requests"
      value={fmtTokens(requests)}
      detail="Gateway calls in this window"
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
