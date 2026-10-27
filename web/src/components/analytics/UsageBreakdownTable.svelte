<script lang="ts">
  import Icon from '../../lib/ui/Icon.svelte'
  // Breakdown — Cartethyia's ranked bar list: each group is a row whose fill is
  // proportional to the largest group in the window, with the hit count, cost
  // and token total right-aligned in mono. It replaces the sortable table this
  // panel used to be: a table reads like an audit log, and this panel answers
  // one question — which model/provider/key is carrying the traffic.
  import { fmtTokens } from '../../lib/compactNumber'
  import { costIn } from '../../lib/currency.svelte'
  import Card from '../../lib/ui/Card.svelte'
  import {
    fmt,
    providerDisplayName,
    TABLE_OPTIONS,
    type StatsData,
    type TableView,
    type ViewMode,
    type UsageItem,
  } from './types'

  let { stats = {} }: { stats?: StatsData } = $props()

  let tableView = $state<TableView>('model')
  let viewMode = $state<ViewMode>('costs')

  interface Row {
    key: string
    label: string
    requests: number
    cost: number
    tokens: number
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
        cost: item.cost ?? 0,
        tokens: (item.promptTokens ?? 0) + (item.completionTokens ?? 0),
      }))
      .sort((a, b) => b.requests - a.requests)
  )

  const maxRequests = $derived(rows.reduce((max, row) => Math.max(max, row.requests), 1))
  const totalRequests = $derived(rows.reduce((sum, row) => sum + row.requests, 0))
  const subtitle = $derived(
    rows.length === 0
      ? 'No traffic in this period'
      : `${rows.length} ${rows.length === 1 ? 'group' : 'groups'} · ${fmt(totalRequests)} hits`
  )
</script>

<Card title="Breakdown" {subtitle} padding="none" class="min-w-0">
  {#snippet icon()}
    <Icon name="category" size={17} />
  {/snippet}

  {#snippet action()}
    <div class="flex flex-wrap items-center justify-end gap-1.5">
      <select
        bind:value={tableView}
        aria-label="Breakdown dimension"
        class="h-7 cursor-pointer rounded-[7px] border border-border-subtle bg-surface-2 px-2 text-[11px] font-semibold text-text-main focus:outline-none focus:border-brand-500/60"
      >
        {#each TABLE_OPTIONS as opt}
          <option value={opt.value}>{opt.label}</option>
        {/each}
      </select>
      <div class="inline-flex items-center gap-0.5 rounded-[7px] border border-border-subtle bg-surface-2 p-0.5" role="group" aria-label="Breakdown value">
        <button
          type="button"
          onclick={() => (viewMode = 'costs')}
          class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold transition-colors {viewMode ===
          'costs'
            ? 'bg-accent text-accent-fg'
            : 'text-text-muted hover:text-text-main'}"
        >
          Costs
        </button>
        <button
          type="button"
          onclick={() => (viewMode = 'tokens')}
          class="cursor-pointer rounded-[5px] px-2 py-0.5 text-[11px] font-semibold transition-colors {viewMode ===
          'tokens'
            ? 'bg-accent text-accent-fg'
            : 'text-text-muted hover:text-text-main'}"
        >
          Tokens
        </button>
      </div>
    </div>
  {/snippet}

  <div class="custom-scrollbar flex max-h-[420px] flex-col gap-1.5 overflow-y-auto p-2.5">
    {#if rows.length === 0}
      <div class="px-2 py-8 text-center text-[12px] text-text-muted">
        No usage recorded for this period.
      </div>
    {:else}
      {#each rows as row (row.key)}
        <div
          class="relative min-w-0 overflow-hidden rounded-[9px] border border-border-subtle bg-surface-2"
          title={`${row.label} · ${fmt(row.requests)} hits · ${fmtTokens(row.tokens)} tokens · ~${costIn(row.cost)}`}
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
            <span class="shrink-0 font-code text-[10px] tabular-nums text-text-muted">
              {fmt(row.requests)} hit
            </span>
            {#if viewMode === 'costs'}
              <span class="shrink-0 font-code text-[11px] font-bold tabular-nums text-warning">
                ~{costIn(row.cost)}
              </span>
            {:else}
              <span class="shrink-0 font-code text-[11px] font-bold tabular-nums text-info">
                {fmtTokens(row.tokens)}
              </span>
            {/if}
          </div>
        </div>
      {/each}
    {/if}
  </div>
</Card>
