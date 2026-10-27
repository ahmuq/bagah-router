<script lang="ts">
  // Port of decolua/9router src/shared/components/Input.js
  let {
    label = '',
    type = 'text',
    placeholder = '',
    value = $bindable(''),
    error = '',
    hint = '',
    icon = '',
    disabled = false,
    required = false,
    min = '',
    max = '',
    class: klass = '',
    inputClass = '',
    /**
     * Optional field id. Set it and the label points at the input, so clicking the
     * label focuses the field and a screen reader announces the pair; without one
     * the label is decoration.
     */
    id = ''
  }: {
    label?: string
    type?: string
    placeholder?: string
    /**
     * The field's value. A number is legitimate: Svelte binds `<input
     * type="number">` as a number, so declaring only `string` described the seed
     * and not what the field actually holds after a keystroke.
     */
    value?: string | number
    error?: string
    hint?: string
    icon?: string
    disabled?: boolean
    required?: boolean
    min?: string
    max?: string
    class?: string
    inputClass?: string
    id?: string
  } = $props()
</script>

<div class="flex flex-col gap-1.5 {klass}">
  {#if label}
    <label class="text-sm font-medium text-text-main" for={id || undefined}>
      {label}
      {#if required}<span class="text-red-500 ml-1">*</span>{/if}
    </label>
  {/if}

  <div class="relative">
    {#if icon}
      <div class="absolute inset-y-0 left-0 flex items-center pl-3 pointer-events-none text-text-muted">
        <span class="material-symbols-outlined text-[20px]">{icon}</span>
      </div>
    {/if}
    <input
      id={id || undefined}
      {type}
      {placeholder}
      {disabled}
      {min}
      {max}
      bind:value
      class="w-full py-2 px-3 text-[13px] text-text-main bg-surface-2 rounded-[9px] border border-border-subtle placeholder-text-subtle/80 focus:outline-none focus:border-brand-500/60 focus:ring-2 focus:ring-brand-500/15 transition-[border-color,box-shadow] duration-150 ease-[var(--ease-spring)] disabled:opacity-50 disabled:cursor-not-allowed {icon ? 'pl-9' : ''} {error ? 'border-danger/50 focus:border-danger/60 focus:ring-danger/20' : ''} {inputClass}"
    />
  </div>

  {#if error}
    <p class="text-xs text-red-500 flex items-center gap-1">
      <span class="material-symbols-outlined text-[14px]">error</span>
      {error}
    </p>
  {:else if hint}
    <p class="text-xs text-text-muted">{hint}</p>
  {/if}
</div>
