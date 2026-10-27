<script lang="ts">
  // StatCard — Cartethyia's metric tile: a 10px uppercase label (tone-coloured),
  // a monospace figure, and one line of context under it. The figure is mono and
  // tabular on purpose: these numbers are read as columns down the row, and a
  // proportional face makes 1 and 7 different widths.
  import type { Snippet } from 'svelte'

  type Tone = 'accent' | 'success' | 'warning' | 'info' | 'danger'

  let {
    label,
    value,
    detail = '',
    tone = 'accent',
    valueColor = '',
    icon,
    action,
    title = '',
  }: {
    label: string
    value: string
    detail?: string
    /** Colours the label row only; pass `valueColor` to colour the figure. */
    tone?: Tone
    valueColor?: string
    icon?: Snippet
    action?: Snippet
    title?: string
  } = $props()

  const tones: Record<Tone, string> = {
    accent: 'text-text-muted',
    success: 'text-success',
    warning: 'text-warning',
    info: 'text-info',
    danger: 'text-danger',
  }
</script>

<div class="min-w-0 rounded-[12px] border border-border-subtle bg-surface-2 px-3 py-2.5">
  <div class="flex items-center justify-between gap-2 text-[10px] font-bold uppercase tracking-[0.08em] {tones[tone]}">
    <span class="inline-flex min-w-0 items-center gap-1.5">
      {#if icon}
        <span class="grid shrink-0 place-items-center">{@render icon()}</span>
      {/if}
      <span class="truncate">{label}</span>
    </span>
    {#if action}
      <span class="shrink-0">{@render action()}</span>
    {/if}
  </div>
  <p
    class="mt-1 truncate font-code text-[21px] font-bold leading-[1.15] tabular-nums {valueColor ||
      'text-text-main'}"
    {title}
  >
    {value}
  </p>
  {#if detail}
    <span class="mt-0.5 block truncate text-[11px] text-text-muted">{detail}</span>
  {/if}
</div>
