<script lang="ts">
  import Icon from '../../lib/ui/Icon.svelte'
  // Breakdown — Cartethyia's ranked bar list: each group is a row whose fill is
  // proportional to the largest group in the window, with hits, the ok split,
  // cost and tokens on the right. It replaces the sortable table this panel
  // used to be: a table reads like an audit log, and this panel answers one
  // question — which model/provider/key is carrying the traffic.
  import { fmtTokens } from '../../lib/compactNumber'
  import { costIn } from '../../lib/currency.svelte'
  import Card from '../../lib/ui/Card.svelte'
  import {
    fmt,
    providerDisplayName,
    type StatsData,
    type TableView,
    type UsageItem,
  } from './types'

  let { stats = {} }: { stats?: StatsData } = $props()

  let tableView = $state<TableView>('model')

  interface Row {
    key: string
    label: string
    requests: number
    ok: number | null
    cost: number
    tokens: number
    /** Output tokens per second, null when the window has no timed rows. */
    avgTps: number | null
  }

  function sourceMap(tableView: TableView, stats: StatsData): Record<string, UsageItem> {
    switch (tableView) {
      case 'provider':
        return stats.byProvider || {}
      case 'account':
        return stats.byAccount || {}
      case 'apiKey':
        return stats.byApiKey || {}
      case 'endpoint':
        return stats.byEndpoint || {}
      case 'client':
        return stats.byClient || {}
      case 'clientIp':
        return stats.byClientIp || {}
      default:
        return stats.byModel || {}
    }
  }

  function rowLabel(tableView: TableView, key: string, item: UsageItem): string {
    switch (tableView) {
      case 'account':
        return item.accountName || key
      case 'apiKey':
        return item.keyName || key
      case 'endpoint':
        return item.endpoint || key
      case 'provider':
        return providerDisplayName(key)
      case 'client':
        // A masked client key is already the identity an operator recognises
        // in the key table; the full secret is never stored here.
        return key === 'local-no-key' ? 'No key (local)' : key
      case 'clientIp':
        return key
      default:
        return item.rawModel || key
    }
  }

  const rows = $derived.by((): Row[] =>
    Object.entries(sourceMap(tableView, stats))
      .map(([key, item]) => ({
        key,
        label: rowLabel(tableView, key, item),
        requests: item.requests ?? 0,
        // failedRequests absent = the window's rollup cannot split hits from
        // ok (daily rows written before the field existed), and the row says
        // so by carrying null instead of a confident wrong number.
        ok:
          item.failedRequests == null
            ? null
            : Math.max(0, (item.requests ?? 0) - (item.failedRequests ?? 0)),
        cost: item.cost ?? 0,
        tokens: (item.promptTokens ?? 0) + (item.completionTokens ?? 0),
        avgTps: item.avgTps ?? null,
      }))
      .sort((a, b) => b.requests - a.requests)
  )

  const maxRequests = $derived(rows.reduce((max, row) => Math.max(max, row.requests), 1))
  const totalRequests = $derived(rows.reduce((sum, row) => sum + row.requests, 0))

  // "% ok" across the dimension's buckets. A bucket with an unknown split
  // contributes its requests but no ok count, and one unknown bucket makes the
  // whole percentage unknown — showing 97% when a fifth of the traffic is
  // unaccounted for reads as a health claim the data does not back.
  const totalOk = $derived(rows.reduce((sum, row) => sum + (row.ok ?? 0), 0))
  const splitKnown = $derived(rows.length > 0 && rows.every((row) => row.ok !== null))
  const okPct = $derived(splitKnown && totalRequests > 0 ? Math.round((totalOk / totalRequests) * 100) : null)

  const subtitle = $derived.by(() => {
    if (rows.length === 0) return 'No traffic in this period'
    const parts = [
      `${rows.length} ${rows.length === 1 ? 'group' : 'groups'}`,
      `${fmt(totalRequests)} hits`,
    ]
    if (okPct !== null) parts.push(`${okPct}% ok`)
    return parts.join(' · ')
  })

  const DIMENSIONS: { value: TableView; label: string }[] = [
    { value: 'model', label: 'Model' },
    { value: 'provider', label: 'Provider' },
    { value: 'client', label: 'Client' },
    { value: 'clientIp', label: 'Client IP' },
    { value: 'apiKey', label: 'Key' },
    // Fork extras: the two splits the reference does not expose but the
    // accounts view reads. They ride the same pill row.
    { value: 'account', label: 'Account' },
    { value: 'endpoint', label: 'Endpoint' },
  ]

  // The reference body keeps a fixed height with its own scroll, so the card's
  // height stops breathing as groups come and go — 6 rows, then scroll.
  const BODY_HEIGHT = 'h-[228px]'

  function rowTone(row: Row): string {
    if (row.ok === null) return ''
    if (row.ok === row.requests) return ''
    if (row.ok === 0) return 'text-danger'
    return 'text-warning'
  }
</script>

<Card title="Breakdown" {subtitle} padding="none" class="min-w-0">
  {#snippet icon()}
    <Icon name="category" size={17} />
  {/snippet}

  {#snippet action()}
    <div class="flex flex-wrap items-center justify-end gap-0.5 rounded-[7px] border border-border-subtle bg-surface-2 p-0.5" role="group" aria-label="Breakdown dimension">
      {#each DIMENSIONS as dim (dim.value)}
        <button
          type="button"
          onclick={() => (tableView = dim.value)}
          class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold transition-colors {tableView ===
          dim.value
            ? 'bg-accent text-accent-fg'
            : 'text-text-muted hover:text-text-main'}"
        >
          {dim.label}
        </button>
      {/each}
    </div>
  {/snippet}

  <div class="space-y-1.5 px-2 pb-2 pt-1">
    {#if rows.length === 0}
      <div class="px-2 py-10 text-center">
        <p class="font-headline text-[12px] font-semibold text-text-main">No usage for this period</p>
        <p class="mt-1 font-body text-[11px] text-text-muted">Route requests to populate the breakdown.</p>
      </div>
    {:else}
      <div class="{BODY_HEIGHT} overflow-y-auto custom-scrollbar space-y-1.5 pr-0.5">
        {#each rows as row (row.key)}
          <div
            class="relative min-w-0 overflow-hidden rounded-[9px] border border-border-subtle bg-surface-2"
            title={`${row.label} · ${fmt(row.requests)} hits${row.ok !== null ? ` · ${fmt(row.ok)} ok` : ''} · ${fmtTokens(row.tokens)} tokens${row.avgTps !== null ? ` · ${row.avgTps} tok/s` : ''} · ~${costIn(row.cost)}`}
          >
            <div
              aria-hidden="true"
              class="absolute inset-y-0 left-0"
              style="width: {Math.max(2, (row.requests / maxRequests) * 100)}%; background: linear-gradient(to right, color-mix(in srgb, var(--app-accent) 22%, transparent), transparent)"
            ></div>
            <div class="relative flex min-w-0 items-center justify-between gap-3 px-3 py-2">
              <span class="min-w-0 flex-1 truncate font-code text-[11px] font-semibold text-text-main">
                {row.label}
              </span>
              <span class="shrink-0 font-code text-[10px] tabular-nums {rowTone(row) || 'text-text-muted'}">
                {fmt(row.requests)} hit{row.ok !== null ? ` · ${fmt(row.ok)} ok` : ''}
              </span>
              <span class="shrink-0 font-code text-[11px] font-bold tabular-nums text-warning">
                ~{costIn(row.cost)}
              </span>
              {#if tableView === 'model' && row.avgTps !== null}
                <span
                  class="shrink-0 font-code text-[10px] tabular-nums text-success"
                  title="Average generation speed in this window, measured between the first and last streamed token"
                >
                  {row.avgTps.toFixed(1)} tok/s
                </span>
              {/if}
              <span class="shrink-0 font-code text-[11px] font-bold tabular-nums text-info">
                {fmtTokens(row.tokens)}
              </span>
            </div>
          </div>
        {/each}
      </div>
    {/if}
  </div>
</Card>
