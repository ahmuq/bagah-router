<script lang="ts">
  import { api, type SystemVersionInfo } from '../api/client'
  import { TAB_ROUTES, type ActiveTab } from '../lib/router'
  import { isNavLinkActive, orderedNavGroups } from '../lib/nav'

  export type { ActiveTab }
  let {
    activeTab = $bindable('endpoint'),
    navigate = (tab: ActiveTab) => {
      activeTab = tab
    },
    activeConnections = 0,
    totalConnections = 0,
    isOpen = false,
    onClose,
    showUpdateModal = $bindable(false),
    updateInfo = $bindable(null),
    version = $bindable(''),
    hiddenNav,
    navOrder,
    brandName = '',
    brandLogo = '',
  }: {
    activeTab: ActiveTab
    navigate?: (tab: ActiveTab, replace?: boolean) => void
    activeConnections?: number
    totalConnections?: number
    /** Drawer state on a phone; the rail is a fixed panel there (§ shell CSS). */
    isOpen?: boolean
    onClose?: () => void
    showUpdateModal?: boolean
    updateInfo?: SystemVersionInfo | null
    version?: string
    hiddenNav?: string[]
    navOrder?: string[]
    brandName?: string
    brandLogo?: string
  } = $props()
  // The white-label branding card in Settings writes these two; an empty value
  // falls back to the project's own name and favicon, so an operator who never
  // opens that card sees exactly what the sidebar showed before.
  const displayBrandName = $derived(brandName || '9router-go')
  const displayBrandLogo = $derived(brandLogo || '/favicon.svg')

  // Media providers accordion (collapsed by default)
  let isMediaOpen = $state(false)

  $effect(() => {
    api
      .getSystemVersion()
      .then((v) => {
        if (v) {
          version = v.currentVersion || ''
          if (v.hasUpdate) {
            updateInfo = v
          }
        }
      })
      .catch(() => {})

    const timer = setTimeout(() => {
      api
        .checkUpdate()
        .then((v) => {
          if (v) {
            version = v.currentVersion || version
            if (v.hasUpdate) {
              updateInfo = v
            }
          }
        })
        .catch(() => {})
    }, 2500)

    return () => clearTimeout(timer)
  })

  function handleNav(tab: ActiveTab, e?: MouseEvent) {
    if (e) {
      if (e.ctrlKey || e.metaKey || e.shiftKey || e.altKey || (e.button !== undefined && e.button !== 0)) return
      e.preventDefault()
    }
    navigate(tab)
    onClose?.()
  }

  // The sidebar and the Settings > Sidebar switch read the same entry list
  // (web/src/lib/nav.ts), so a hidden entry is hidden in both.
  const navGroups = $derived(orderedNavGroups(hiddenNav, navOrder))
</script>

<!--
  The rail is one glass panel: brand header, grouped navigation, footer card.
  Group headings are the 10px uppercase eyebrows Cartethyia uses, because the
  entries below them are two levels of hierarchy apart and the label is what
  makes that legible without a divider for every group.
-->
<aside class="app-sidebar {isOpen ? 'is-open' : ''}" aria-label="Dashboard navigation">
  <div class="brand-header">
    <a
      href={TAB_ROUTES.endpoint}
      onclick={(e) => handleNav('endpoint', e)}
      class="brand-icon"
      aria-label={displayBrandName}
    >
      <img src={displayBrandLogo} alt="" class="w-full h-full object-contain p-1" />
    </a>
    <div class="brand-meta">
      <span class="brand-name">{displayBrandName}</span>
      <div class="brand-version-badge">
        <span class="brand-version-link">{version ? `v${version}` : 'v1.9.9'}</span>
        {#if updateInfo && updateInfo.hasUpdate}
          <button
            type="button"
            class="brand-update-badge"
            title={updateInfo.latestVersion
              ? `Update available: v${updateInfo.latestVersion} — how to install it`
              : 'A newer release is available'}
            onclick={() => (showUpdateModal = true)}
          >
            <span class="material-symbols-outlined" style="font-size:11px">rocket_launch</span>
            {updateInfo.latestVersion ? `Update v${updateInfo.latestVersion}` : 'update'}
          </button>
        {/if}
      </div>
    </div>
    {#if onClose}
      <button
        type="button"
        class="topbar-icon-button rail-close"
        onclick={onClose}
        aria-label="Close navigation"
      >
        <span class="material-symbols-outlined" style="font-size:16px">close</span>
      </button>
    {/if}
  </div>

  <nav class="flex-1 min-h-0 overflow-y-auto custom-scrollbar py-1.5" aria-label="Main">
    {#each navGroups as group (group.id)}
      <div class="nav-group-section">
        {#if group.label}
          <p class="nav-group-title">{group.label}</p>
        {:else}
          <p class="nav-group-title">Main</p>
        {/if}
        <div class="space-y-0.5">
          {#each group.entries as entry (entry.id)}
            {#if entry.kind === 'accordion'}
              <button
                type="button"
                onclick={() => (isMediaOpen = !isMediaOpen)}
                class="nav-link-item {activeTab.startsWith('media-') ? 'active' : ''}"
                aria-expanded={isMediaOpen}
              >
                <span class="nav-link-icon">
                  <span class="material-symbols-outlined">{entry.icon}</span>
                </span>
                <span class="flex-1 text-left truncate">{entry.label}</span>
                <span
                  class="material-symbols-outlined transition-transform duration-200"
                  style="font-size:14px; transform: {isMediaOpen ? 'rotate(180deg)' : 'rotate(0deg)'}"
                >
                  expand_more
                </span>
              </button>

              {#if isMediaOpen}
                <div class="ml-3 border-l border-border-subtle pl-1.5 space-y-0.5">
                  {#each entry.children as child (child.id)}
                    {@const childActive = isNavLinkActive(child.id, activeTab)}
                    <a
                      href={TAB_ROUTES[child.id]}
                      onclick={(e) => handleNav(child.id, e)}
                      class="nav-link-item {childActive ? 'active' : ''}"
                    >
                      <span class="nav-link-icon">
                        <span class="material-symbols-outlined" style="font-size:16px">{child.icon}</span>
                      </span>
                      <span class="truncate">{child.label}</span>
                    </a>
                  {/each}
                </div>
              {/if}
            {:else}
              {@const active = isNavLinkActive(entry.id, activeTab)}
              <a
                href={TAB_ROUTES[entry.id]}
                onclick={(e) => handleNav(entry.id, e)}
                class="nav-link-item {active ? 'active' : ''}"
                aria-current={active ? 'page' : undefined}
              >
                <span class="nav-link-icon">
                  <span class="material-symbols-outlined {active ? 'fill-1' : ''}">{entry.icon}</span>
                </span>
                <span class="truncate">{entry.label}</span>
              </a>
            {/if}
          {/each}
        </div>
      </div>
    {/each}
  </nav>

  <!-- Footer card: the one live number an operator checks from every page. -->
  <div class="sidebar-user-card">
    <div class="user-card-content">
      <div class="user-avatar" aria-hidden="true">GW</div>
      <div class="user-info">
        <p class="user-name">Providers</p>
        <p class="user-role">{activeConnections} of {totalConnections} connected</p>
      </div>
      <span
        class="material-symbols-outlined {activeConnections > 0 ? 'text-success' : 'text-text-subtle'}"
        style="font-size:16px"
        aria-hidden="true"
      >
        radio_button_checked
      </span>
    </div>
  </div>
</aside>
