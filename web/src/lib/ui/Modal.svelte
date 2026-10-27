<script lang="ts">
  // Port of decolua/9router src/shared/components/Modal.js
  import type { Snippet } from 'svelte'

  let {
    isOpen = false,
    onClose,
    title = '',
    icon = '',
    size = 'md',
    closeOnOverlay = true,
    showTrafficLights = true,
    class: klass = '',
    children,
    footer
  }: {
    isOpen?: boolean
    onClose?: () => void
    title?: string
    icon?: string
    size?: 'sm' | 'md' | 'lg' | 'xl' | 'full'
    closeOnOverlay?: boolean
    showTrafficLights?: boolean
    class?: string
    children?: Snippet
    footer?: Snippet
  } = $props()

  const sizes = {
    sm: 'max-w-sm',
    md: 'max-w-md',
    lg: 'max-w-lg',
    xl: 'max-w-xl',
    full: 'max-w-4xl'
  }

  // Lock background scroll while the modal is open.
  $effect(() => {
    if (!isOpen) return
    const previous = document.body.style.overflow
    document.body.style.overflow = 'hidden'
    return () => {
      document.body.style.overflow = previous
    }
  })

  $effect(() => {
    if (!isOpen) return
    const handleEscape = (e: KeyboardEvent) => {
      if (e.key === 'Escape') onClose?.()
    }
    document.addEventListener('keydown', handleEscape)
    return () => document.removeEventListener('keydown', handleEscape)
  })
</script>

{#if isOpen}
  <div class="fixed inset-0 z-50 flex items-center justify-center p-4">
    <!-- svelte-ignore a11y_no_static_element_interactions -->
    <div
      class="absolute inset-0 bg-black/50 backdrop-blur-[2px] fade-in"
      onclick={closeOnOverlay ? () => onClose?.() : undefined}
      onkeydown={(e) => e.key === 'Escape' && onClose?.()}
      role="presentation"
    ></div>

    <div
      class="relative w-full bg-popover border border-border-subtle rounded-[12px] shadow-[var(--shadow-popout)] fade-in {sizes[size]} {klass}"
    >
      {#if title || showTrafficLights}
        <div class="flex items-center justify-between gap-3 px-4 py-3 border-b border-border-subtle">
          <div class="flex items-center min-w-0">
            {#if title}
              <h2 class="flex items-center gap-2 text-[13px] font-semibold text-text-main truncate">
                {#if icon}
                  <span class="material-symbols-outlined text-[17px] text-text-muted">{icon}</span>
                {/if}
                {title}
              </h2>
            {/if}
          </div>
          <button
            type="button"
            onclick={() => onClose?.()}
            aria-label="Close"
            class="topbar-icon-button"
          >
            <span class="material-symbols-outlined" style="font-size:17px">close</span>
          </button>
        </div>
      {/if}

      <div class="p-4 max-h-[calc(85vh-100px)] overflow-y-auto custom-scrollbar">
        {@render children?.()}
      </div>

      {#if footer}
        <div class="flex items-center justify-end gap-2 px-4 py-3 border-t border-border-subtle">
          {@render footer()}
        </div>
      {/if}
    </div>
  </div>
{/if}
