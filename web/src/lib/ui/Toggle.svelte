<script lang="ts">
  // Toggle — Cartethyia's switch: a 30×17 track that fills with the accent colour
  // when on, and a white thumb that slides 13px. The thumb stays white in both
  // themes on purpose: it is the one control that must read as a physical knob
  // against a dark track, and `bg-surface` would vanish into it.
  let {
    checked = false,
    disabled = false,
    label = 'Toggle',
    title = '',
    size = 'md',
    onChange,
    onchange
  }: {
    checked?: boolean
    disabled?: boolean
    label?: string
    title?: string
    size?: 'sm' | 'md'
    onChange?: (value: boolean) => void
    onchange?: (value: boolean) => void
  } = $props()
</script>

<button
  type="button"
  role="switch"
  aria-checked={checked}
  aria-label={label}
  {title}
  {disabled}
  onclick={() => {
    const fn = onChange || onchange
    fn?.(!checked)
  }}
  class="relative inline-flex shrink-0 {size === 'sm' ? 'h-[15px] w-[26px]' : 'h-[17px] w-[30px]'} items-center rounded-full border transition-colors duration-150 ease-[var(--ease-spring)] cursor-pointer disabled:opacity-50 disabled:cursor-not-allowed {checked
    ? 'bg-accent border-accent'
    : 'bg-surface-3 border-border'}"
>
  <span
    class="inline-block {size === 'sm' ? 'h-[11px] w-[11px]' : 'h-[13px] w-[13px]'} transform rounded-full bg-white shadow-sm transition-transform duration-150 ease-[var(--ease-spring)] {checked
      ? (size === 'sm' ? 'translate-x-[12px]' : 'translate-x-[14px]')
      : 'translate-x-[1px]'}"
  ></span>
</button>
