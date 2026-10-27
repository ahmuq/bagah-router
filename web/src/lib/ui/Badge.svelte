<script lang="ts">
  // Port of decolua/9router src/shared/components/Badge.js
  import type { Snippet } from 'svelte'

  type Tone = 'default' | 'neutral' | 'primary' | 'success' | 'warning' | 'danger' | 'error' | 'info' | 'outline'

  let {
    tone,
    variant = 'default',
    size = 'md',
    dot = false,
    class: klass = '',
    children
  }: {
    tone?: Tone
    variant?: Tone
    size?: 'sm' | 'md' | 'lg'
    dot?: boolean
    class?: string
    children?: Snippet
  } = $props()

  const activeTone = $derived(tone || variant || 'default')

  const tones: Record<string, string> = {
    default: 'bg-surface-2 text-text-muted',
    neutral: 'bg-surface-2 text-text-muted',
    outline: 'bg-transparent text-text-muted border border-border',
    primary: 'bg-accent-soft text-text-main',
    success: 'bg-success/15 text-success',
    warning: 'bg-warning/15 text-warning',
    danger: 'bg-danger/15 text-danger',
    error: 'bg-danger/15 text-danger',
    info: 'bg-info/15 text-info',
  }

  const dotColors: Record<string, string> = {
    default: 'bg-text-muted',
    neutral: 'bg-text-muted',
    outline: 'bg-text-muted',
    primary: 'bg-brand-500',
    success: 'bg-emerald-500',
    warning: 'bg-amber-500',
    danger: 'bg-red-500',
    error: 'bg-red-500',
    info: 'bg-blue-500',
  }

  const sizeClasses: Record<string, string> = {
    sm: 'text-[10px] px-1.5 py-[1px]',
    md: 'text-[11px] px-2 py-0.5',
    lg: 'text-xs px-2.5 py-1',
  }
</script>

<span
  class="inline-flex items-center gap-1.5 rounded-[6px] font-semibold whitespace-nowrap {sizeClasses[size] || sizeClasses.md} {tones[activeTone] || tones.default} {klass}"
>
  {#if dot}
    <span class="w-1.5 h-1.5 rounded-full shrink-0 {dotColors[activeTone] || 'bg-current'}"></span>
  {/if}
  {@render children?.()}
</span>
