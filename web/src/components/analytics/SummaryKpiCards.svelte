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

  // Token scale for the three token tiles: the reference's cycle
  // exact → K → M → B → default, shared by every tile and mirrored into
  // ?scale= so a shared URL shows the same unit.
  type TokenScale = 'auto' | 'k' | 'm' | 'b' | 'raw'
  const SCALE_ORDER: TokenScale[] = ['auto', 'k', 'm', 'b', 'raw']
  const SCALE_LABEL: Record<TokenScale, string> = { auto: 'Auto', k: 'K', m: 'M', b: 'B', raw: 'Exact' }
  function initialScale(): TokenScale {
    if (typeof window === 'undefined') return 'auto'
    const value = new URLSearchParams(window.location.search).get('scale')
    return value && (SCALE_ORDER as string[]).includes(value) ? (value as TokenScale) : 'auto'
  }
  let tokenScale = $state<TokenScale>(initialScale())

  function cycleScale() {
    const next = SCALE_ORDER[(SCALE_ORDER.indexOf(tokenScale) + 1) % SCALE_ORDER.length]
    tokenScale = next
    if (typeof window === 'undefined') return
    const url = new URL(window.location.href)
    if (next === 'auto') url.searchParams.delete('scale')
    else url.searchParams.set('scale', next)
    window.history.replaceState(window.history.state, '', url.toString())
  }

  function fmtScaled(value: number | undefined): string {
    const v = value ?? 0
    switch (tokenScale) {
      case 'raw':
        return v.toLocaleString()
      case 'k':
        return `${(v / 1_000).toFixed(1)}K`
      case 'm':
        return `${(v / 1_000_000).toFixed(2)}M`
      case 'b':
        return `${(v / 1_000_000_000).toFixed(2)}B`
      default:
        return fmtTokens(v)
    }
  }

  const requests = $derived(stats.totalRequests ?? 0)
  const promptTokens = $derived(stats.totalPromptTokens ?? 0)
  const cachedTokens = $derived(stats.totalCachedTokens ?? 0)
  // Share of the prompt the cache served, not of all tokens: a cached token is a
  // prompt token that did not have to be re-sent. A window with no prompt tokens
  // has no rate to report, and `—` says that instead of a fabricated 0%.
  const cacheHitRate = $derived(
    promptTokens > 0 ? Math.round((cachedTokens / promptTokens) * 1000) / 10 : null
  )

  // Success is the other half of the same story the request count tells: a
  // window with no request has no rate to report, so the tile prints a dash
  // rather than a fabricated 100%.
  const successRate = $derived(stats.successRate ?? null)
  const successValue = $derived(successRate == null ? '—' : `${successRate.toFixed(1)}%`)
  let successTone: 'success' | 'warning' | 'danger' | 'accent' = $derived(
    successRate == null
      ? 'accent'
      : successRate >= 95
        ? 'success'
        : successRate >= 80
          ? 'warning'
          : 'danger'
  )
  const successValueColor: Record<'success' | 'warning' | 'danger' | 'accent', string> = {
    success: 'text-success',
    warning: 'text-warning',
    danger: 'text-danger',
    accent: 'text-text-muted',
  }
  const successDetail = $derived.by(() => {
    const total = requests
    if (total <= 0) return 'No requests recorded'
    const errors = stats.totalErrors ?? 0
    return `${(total - errors).toLocaleString()}/${total.toLocaleString()} success`
  })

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
      `${fmtScaled((stats.totalPromptTokens ?? 0) + (stats.totalCompletionTokens ?? 0))} tokens`,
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

  <div class="grid min-w-0 grid-cols-1 gap-2 sm:grid-cols-2 lg:grid-cols-6">
    <StatCard
      label="Requests"
      value={fmtTokens(requests)}
      detail={requestsDetail}
      title={String(requests)}
    />
    <StatCard
      label="Success rate"
      value={successValue}
      detail={successDetail}
      tone={successTone}
      valueColor={successValueColor[successTone]}
      title={successValue}
    />
    <StatCard
      label="Input tokens"
      value={fmtScaled(promptTokens)}
      detail="Prompt tokens"
      tone="info"
      title={String(promptTokens)}
    >
      {#snippet action()}
        <button
          type="button"
          onclick={cycleScale}
          class="cursor-pointer rounded-[4px] border border-border-subtle bg-surface px-1 font-code text-[9px] font-bold text-text-muted transition-colors hover:text-text-main"
          title="Token unit — click to cycle Auto → K → M → B → Exact (shared by all token tiles, kept in ?scale=)"
        >{SCALE_LABEL[tokenScale]}</button>
      {/snippet}
    </StatCard>
    <StatCard
      label="Cached tokens"
      value={fmtScaled(cachedTokens)}
      detail={cacheHitRate === null ? 'Cache hit rate' : `${cacheHitRate}% cache hit rate`}
      tone="info"
      title={String(cachedTokens)}
    >
      {#snippet action()}
        <button
          type="button"
          onclick={cycleScale}
          class="cursor-pointer rounded-[4px] border border-border-subtle bg-surface px-1 font-code text-[9px] font-bold text-text-muted transition-colors hover:text-text-main"
          title="Token unit — click to cycle Auto → K → M → B → Exact (shared by all token tiles, kept in ?scale=)"
        >{SCALE_LABEL[tokenScale]}</button>
      {/snippet}
    </StatCard>
    <StatCard
      label="Output tokens"
      value={fmtScaled(stats.totalCompletionTokens)}
      detail="Completion tokens"
      tone="success"
      title={String(stats.totalCompletionTokens ?? 0)}
    >
      {#snippet action()}
        <button
          type="button"
          onclick={cycleScale}
          class="cursor-pointer rounded-[4px] border border-border-subtle bg-surface px-1 font-code text-[9px] font-bold text-text-muted transition-colors hover:text-text-main"
          title="Token unit — click to cycle Auto → K → M → B → Exact (shared by all token tiles, kept in ?scale=)"
        >{SCALE_LABEL[tokenScale]}</button>
      {/snippet}
    </StatCard>
    <StatCard
      label="Est. cost"
      value={`~${costIn(stats.totalCost ?? 0)}`}
      detail="Estimated, not billing"
      tone="warning"
      valueColor="text-warning"
    />
  </div>
</Card>
