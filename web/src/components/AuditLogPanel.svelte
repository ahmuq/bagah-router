<script lang="ts">
  // Read-only view of the admin audit trail: every privileged dashboard
  // mutation, newest first, cursor-paginated. Filters mirror the backend's
  // query contract (action, actor) so a page never contradicts the server.
  import { RefreshCw } from 'lucide-svelte'
  import Button from '../lib/ui/Button.svelte'
  import Icon from '../lib/ui/Icon.svelte'
  import { api, type AuditLogEntry } from '../api/client'

  const PAGE_SIZE = 50

  let entries = $state<AuditLogEntry[]>([])
  let nextCursor = $state('')
  let loading = $state(false)
  let error = $state('')
  let actionFilter = $state('')
  let actorFilter = $state('')
  let detailOpenId = $state('')

  async function load(reset: boolean) {
    loading = true
    error = ''
    try {
      const page = await api.getAuditLogs(
        PAGE_SIZE,
        reset ? '' : nextCursor,
        actionFilter.trim(),
        actorFilter.trim()
      )
      entries = reset ? (page.entries ?? []) : [...entries, ...(page.entries ?? [])]
      nextCursor = page.nextCursor ?? ''
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      if (reset) entries = []
    } finally {
      loading = false
    }
  }

  function applyFilters() {
    load(true)
  }

  load(true)

  /** Human labels for the backend's action vocabulary. A stored row outlives
   * the emit site that wrote it, so unknown actions fall through to the
   * prettifier instead of rendering blank. */
  const ACTION_LABELS: Record<string, string> = {
    'api_key.created': 'API key created',
    'api_key.updated': 'API key updated',
    'api_key.toggled': 'API key toggled',
    'api_key.rotated': 'API key rotated',
    'api_key.revoked': 'API key revoked',
    'api_key.quota_reset': 'API key quota reset',
    'api_key.models_set': 'API key allowlist set',
    'provider.created': 'Provider created',
    'provider.updated': 'Provider updated',
    'provider.deleted': 'Provider deleted',
    'provider.models.registered': 'Provider models registered',
    'provider.models.bulk_deleted': 'Provider models bulk-deleted',
    'provider_account.created': 'Provider account connected',
    'provider_account.updated': 'Provider account updated',
    'provider_account.deleted': 'Provider account deleted',
    'model_alias.created': 'Model alias created',
    'model_alias.updated': 'Model alias updated',
    'model_alias.deleted': 'Model alias deleted',
    'model_limits.updated': 'Model limits updated',
    'model_combo.created': 'Combo created',
    'model_combo.updated': 'Combo updated',
    'model_combo.deleted': 'Combo deleted',
    'network_pool.created': 'Network pool created',
    'network_pool.updated': 'Network pool updated',
    'network_pool.deleted': 'Network pool deleted',
    'share_link.created': 'Share link created',
    'share_link.revoked': 'Share link revoked',
    'guardrail_policy.created': 'Guardrail policy created',
    'guardrail_policy.updated': 'Guardrail policy updated',
    'guardrail_policy.deleted': 'Guardrail policy deleted',
    'settings.runtime.updated': 'Runtime settings updated',
    'settings.gateway_switch.updated': 'Gateway switch toggled',
    'console.password_changed': 'Console password changed',
    'console_logs.cleared': 'Console logs cleared',
    'backup.imported': 'Backup restored',
    'backup.prune': 'Request details pruned',
    'backup.vacuum': 'Database vacuumed',
  }

  const ACRONYMS: Record<string, string> = { api: 'API', ip: 'IP', cli: 'CLI' }

  function prettifyAction(action: string): string {
    return action
      .split('.')
      .map((part) =>
        part
          .split(/[_-]+/)
          .filter(Boolean)
          .map((word) => ACRONYMS[word.toLowerCase()] ?? word.charAt(0).toUpperCase() + word.slice(1))
          .join(' ')
      )
      .join(' · ')
  }

  function actionLabel(action: string): string {
    return ACTION_LABELS[action] ?? prettifyAction(action)
  }

  function fmtTime(iso: string): string {
    const d = new Date(iso)
    if (Number.isNaN(d.getTime())) return iso
    return d.toLocaleString()
  }

</script>

<div class="flex flex-col">
  <div class="flex flex-wrap items-center gap-2 border-b border-border-subtle px-4 py-2.5">
    <span class="text-[11px] text-text-muted">Every privileged dashboard mutation, newest first. The trail is
      append-only: rows record who acted and which keys changed, never the values.</span>
    <div class="ml-auto flex flex-wrap items-center gap-2">
      <input
        type="search"
        placeholder="Action (e.g. api_key.)"
        bind:value={actionFilter}
        aria-label="Filter by action"
        class="w-40 rounded-[8px] border border-border bg-surface px-2.5 py-1.5 text-xs text-text-main placeholder:text-text-muted focus:border-brand-500 focus:outline-none"
      />
      <input
        type="search"
        placeholder="Actor"
        bind:value={actorFilter}
        aria-label="Filter by actor"
        class="w-32 rounded-[8px] border border-border bg-surface px-2.5 py-1.5 text-xs text-text-main placeholder:text-text-muted focus:border-brand-500 focus:outline-none"
      />
      <Button size="sm" variant="outline" onclick={applyFilters} disabled={loading}>
        <RefreshCw class="h-3.5 w-3.5 {loading ? 'animate-spin' : ''}" />
        Apply
      </Button>
    </div>
  </div>

  {#if error}
    <div role="alert" class="border-b border-red-500/30 bg-red-500/5 px-4 py-3 text-xs text-red-600 dark:text-red-400">
      Could not load the audit trail: {error}
    </div>
  {/if}

  <div class="custom-scrollbar max-h-[calc(100vh-320px)] min-h-[260px] overflow-y-auto">
    {#if entries.length === 0 && !loading && !error}
      <div class="flex h-full min-h-[220px] flex-col items-center justify-center gap-1.5 px-6 text-center">
        <p class="text-sm text-text-main">No audit rows yet</p>
        <p class="max-w-md text-xs text-text-muted">
          Every privileged mutation — provider edits, key changes, settings writes, backups — lands here the
          moment it happens.
        </p>
      </div>
    {:else}
      <table class="w-full border-collapse text-left font-body text-xs">
        <thead class="sticky top-0 bg-surface-2 text-[10px] uppercase tracking-wider text-text-muted">
          <tr>
            <th class="px-4 py-2 font-semibold">When</th>
            <th class="px-4 py-2 font-semibold">Actor</th>
            <th class="px-4 py-2 font-semibold">Action</th>
            <th class="px-4 py-2 font-semibold">Target</th>
            <th class="px-4 py-2 font-semibold">Detail</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-border-subtle/60">
          {#each entries as row (row.id)}
            <tr class="hover:bg-surface-2/60">
              <td class="whitespace-nowrap px-4 py-2 font-code text-[11px] tabular-nums text-text-muted">
                {fmtTime(row.createdAt)}
              </td>
              <td class="px-4 py-2">
                <span class="inline-flex max-w-[160px] items-center gap-1 truncate font-mono text-[11px] text-text-main" title={row.actor}>
                  <Icon name="person" size={12} class="shrink-0 text-text-muted" />
                  {row.actor}
                </span>
              </td>
              <td class="px-4 py-2">
                <span title={row.action} class="font-medium text-text-main">{actionLabel(row.action)}</span>
              </td>
              <td class="max-w-[220px] truncate px-4 py-2 font-mono text-[11px] text-text-muted" title={row.target}>
                {row.target || '—'}
              </td>
              <td class="max-w-[280px] px-4 py-2">
                {#if row.detail}
                  {#if detailOpenId === row.id}
                    <pre class="whitespace-pre-wrap break-all font-code text-[10px] text-text-muted">{JSON.stringify(
                      JSON.parse(row.detail),
                      null,
                      2
                    )}</pre>
                    <button
                      type="button"
                      class="cursor-pointer text-[10px] text-brand-500 hover:underline"
                      onclick={() => (detailOpenId = '')}
                    >
                      hide
                    </button>
                  {:else}
                    <button
                      type="button"
                      title={row.detail}
                      class="cursor-pointer truncate text-left font-mono text-[11px] text-text-muted hover:text-text-main"
                      onclick={() => (detailOpenId = detailOpenId === row.id ? '' : row.id)}
                    >
                      {row.detail}
                    </button>
                  {/if}
                {:else}
                  <span class="text-text-subtle">—</span>
                {/if}
              </td>
            </tr>
          {/each}
        </tbody>
      </table>
    {/if}
  </div>

  <div class="flex items-center justify-between border-t border-border-subtle px-4 py-2 text-[11px] text-text-muted">
    <span class="tabular-nums">Showing {entries.length} rows{nextCursor ? ' · more available' : ''}</span>
    {#if nextCursor}
      <Button size="sm" variant="outline" onclick={() => load(false)} disabled={loading}>
        {loading ? 'Loading…' : 'Load older rows'}
      </Button>
    {/if}
  </div>
</div>
