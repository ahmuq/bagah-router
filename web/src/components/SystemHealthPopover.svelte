<script lang="ts">
  /**
   * The bell in the topbar: process health and release status, in a popover.
   *
   * The reference console keeps these tiles behind the bell rather than on the
   * Overview page — they answer "is this box healthy?" on demand, and a page
   * that polls them all day costs reads nobody asked for. The popover fetches
   * on open and stops when it closes.
   */
  import { onDestroy } from 'svelte'
  import { api, type SystemVersionInfo } from '../api/client'
  import { portal } from '../lib/ui/portal'
  import Icon from '../lib/ui/Icon.svelte'
  import { fmtTokens } from '../lib/compactNumber'

  interface Health {
    uptimeSeconds?: number
    rssBytes?: number
    cpuPercent?: number
    goroutines?: number
    goVersion?: string
    platform?: string
    cpuCount?: number
    pid?: number
  }

  let open = $state(false)
  let health = $state<Health | null>(null)
  let version = $state<SystemVersionInfo | null>(null)
  let loading = $state(false)
  let failed = $state(false)

  let panel: HTMLDivElement | null = $state(null)
  let trigger: HTMLButtonElement | null = $state(null)

  function formatUptime(seconds?: number): string {
    if (!seconds || seconds < 0) return '—'
    const days = Math.floor(seconds / 86400)
    const hours = Math.floor((seconds % 86400) / 3600)
    const minutes = Math.floor((seconds % 3600) / 60)
    if (days > 0) return `${days}d ${hours}h`
    if (hours > 0) return `${hours}h ${minutes}m`
    return `${minutes}m`
  }

  async function load() {
    loading = true
    failed = false
    const [h, v] = await Promise.allSettled([api.getSystemHealth(), api.getSystemVersion()])
    if (h.status === 'fulfilled') health = h.value
    if (v.status === 'fulfilled') version = v.value
    failed = h.status === 'rejected' && v.status === 'rejected'
    loading = false
  }

  function toggle() {
    open = !open
    if (open) void load()
  }

  function onKeydown(event: KeyboardEvent) {
    if (event.key === 'Escape') open = false
  }

  $effect(() => {
    if (!open) return
    const onDown = (event: MouseEvent) => {
      const target = event.target as Node | null
      if (panel?.contains(target) || trigger?.contains(target)) return
      open = false
    }
    document.addEventListener('mousedown', onDown)
    document.addEventListener('keydown', onKeydown)
    return () => {
      document.removeEventListener('mousedown', onDown)
      document.removeEventListener('keydown', onKeydown)
    }
  })

  onDestroy(() => {
    document.removeEventListener('keydown', onKeydown)
  })

  const rssMb = $derived(health?.rssBytes ? health.rssBytes / 1024 / 1024 : 0)
  const updateAvailable = $derived(version?.hasUpdate === true)
</script>

<button
  bind:this={trigger}
  type="button"
  class="topbar-icon-button relative"
  onclick={toggle}
  aria-label="System health"
  aria-expanded={open}
  title="System health"
>
  <Icon name="notifications" size={17} />
  {#if updateAvailable}
    <span class="absolute right-1.5 top-1.5 size-1.5 rounded-full bg-warning"></span>
  {/if}
</button>

{#if open}
  <div
    bind:this={panel}
    use:portal
    class="fixed right-3 top-[64px] z-[80] w-[min(92vw,340px)] rounded-[12px] border border-border-subtle bg-popover p-3 shadow-[var(--shadow-popout)]"
    role="dialog"
    aria-label="System health"
  >
    <div class="flex items-center justify-between gap-2 border-b border-border-subtle pb-2">
      <div class="flex items-center gap-2">
        <Icon name="monitor_heart" size={16} class="text-text-muted" />
        <div>
          <p class="text-[12px] font-bold text-text-main">System health</p>
          <p class="font-code text-[10px] text-text-subtle">
            {version?.currentVersion ? `v${version.currentVersion}` : 'Gateway process'}
          </p>
        </div>
      </div>
      <button type="button" class="topbar-icon-button" onclick={() => (open = false)} aria-label="Close">
        <Icon name="close" size={14} />
      </button>
    </div>

    {#if loading && !health}
      <p class="flex items-center gap-2 py-6 text-[11px] text-text-muted">
        <Icon name="progress_activity" size={14} class="animate-spin" /> Reading process…
      </p>
    {:else if failed}
      <p class="py-4 text-[11px] text-danger" role="alert">The gateway did not answer.</p>
    {:else if health}
      <dl class="mt-2 grid grid-cols-2 gap-2">
        <div class="rounded-[9px] border border-border-subtle bg-surface-2 p-2">
          <dt class="text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Uptime</dt>
          <dd class="mt-0.5 font-code text-[12px] font-semibold tabular-nums">{formatUptime(health.uptimeSeconds)}</dd>
        </div>
        <div class="rounded-[9px] border border-border-subtle bg-surface-2 p-2">
          <dt class="text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Process RSS</dt>
          <dd class="mt-0.5 font-code text-[12px] font-semibold tabular-nums">
            {health.rssBytes ? `${rssMb.toFixed(1)} MB` : '—'}
          </dd>
        </div>
        <div class="rounded-[9px] border border-border-subtle bg-surface-2 p-2">
          <dt class="text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">CPU</dt>
          <dd class="mt-0.5 font-code text-[12px] font-semibold tabular-nums">
            {health.cpuPercent !== undefined ? `${health.cpuPercent.toFixed(1)}%` : '—'}
          </dd>
        </div>
        <div class="rounded-[9px] border border-border-subtle bg-surface-2 p-2">
          <dt class="text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Goroutines</dt>
          <dd class="mt-0.5 font-code text-[12px] font-semibold tabular-nums">{fmtTokens(health.goroutines)}</dd>
        </div>
      </dl>
      <p class="mt-2 truncate font-code text-[10px] text-text-subtle" title={health.platform}>
        {health.platform} · {health.goVersion} · {health.cpuCount} cores · pid {health.pid}
      </p>
    {/if}

    <div class="mt-3 flex items-center justify-between gap-2 border-t border-border-subtle pt-2">
      {#if updateAvailable}
        <span class="inline-flex items-center gap-1 text-[10px] font-semibold text-warning">
          <Icon name="rocket_launch" size={12} /> v{version?.latestVersion} available
        </span>
      {:else}
        <span class="text-[10px] text-text-subtle">Up to date</span>
      {/if}
      <button
        type="button"
        onclick={() => void load()}
        class="inline-flex cursor-pointer items-center gap-1 rounded-[7px] border border-border-subtle px-2 py-1 text-[10px] font-semibold text-text-muted transition-colors hover:bg-surface-2 hover:text-text-main"
      >
        <Icon name="refresh" size={12} /> Refresh
      </button>
    </div>
  </div>
{/if}
