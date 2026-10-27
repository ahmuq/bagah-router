<script lang="ts">
  // Card — Cartethyia's panel: a bordered surface with a header strip that
  // carries an icon tile, the title, a one-line subtitle and the page's actions.
  // Header and body are separated by a divider that spans the card, which is why
  // the padding moved from the outer box onto the body: an inset divider reads
  // as a floating line rather than as a section boundary.
  import type { Snippet } from 'svelte'

  let {
    title,
    subtitle,
    icon,
    action,
    padding = 'md',
    hover = false,
    elev = false,
    id,
    class: klass = '',
    children
  }: {
    title?: string
    subtitle?: string
    icon?: Snippet
    action?: Snippet
    padding?: 'none' | 'xs' | 'sm' | 'md' | 'lg'
    hover?: boolean
    elev?: boolean
    id?: string
    class?: string
    children?: Snippet
  } = $props()

  // Denser than the pre-reskin scale: Cartethyia's cards breathe through a 2px
  // spacing step and 13px body type, so 24px of padding everywhere read as air.
  const paddings = {
    none: '',
    xs: 'p-2',
    sm: 'p-3',
    md: 'p-4',
    lg: 'p-6',
  }
</script>

<div
  {id}
  class="bg-surface border border-border-subtle rounded-[12px] {elev
    ? 'shadow-[var(--shadow-popout)]'
    : 'shadow-[var(--shadow-card)]'} {hover
    ? 'transition-[transform,border-color,box-shadow] duration-150 ease-[var(--ease-spring)] hover:-translate-y-0.5 hover:border-border hover:shadow-[var(--shadow-popout)] cursor-pointer'
    : ''} {klass}"
>
  {#if title || action}
    <div class="flex flex-wrap items-start justify-between gap-x-4 gap-y-2 px-4 py-3 border-b border-border-subtle">
      <div class="flex items-center gap-2.5 min-w-0">
        {#if icon}
          <div
            class="grid place-items-center size-8 shrink-0 rounded-[9px] border border-border-subtle bg-surface-2 text-text-muted"
          >
            {@render icon()}
          </div>
        {/if}
        <div class="min-w-0">
          {#if title}
            <h3 class="text-[13px] font-semibold text-text-main leading-tight">{title}</h3>
          {/if}
          {#if subtitle}
            <p class="text-[11px] text-text-subtle leading-tight mt-0.5">{subtitle}</p>
          {/if}
        </div>
      </div>
      {#if action}
        <div class="shrink-0">{@render action()}</div>
      {/if}
    </div>
  {/if}
  <div class={paddings[padding]}>
    {@render children?.()}
  </div>
</div>
