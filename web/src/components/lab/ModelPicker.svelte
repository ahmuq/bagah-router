<script lang="ts">
  /**
   * A searchable model picker.
   *
   * The lab used a native `<select>` because it is one element and needs no
   * state. With a real catalog that element becomes a scroll list of hundreds
   * of ids, where the only way to find one is to scroll — so this keeps the
   * single-value contract and puts a filter in front of it, the same shape the
   * combo picker uses.
   */
  import Modal from '../../lib/ui/Modal.svelte'
  import Icon from '../../lib/ui/Icon.svelte'

  interface Props {
    isOpen?: boolean
    onClose?: () => void
    models: string[]
    selected: string
    onSelect: (id: string) => void
  }

  let { isOpen = false, onClose = () => {}, models, selected, onSelect }: Props = $props()

  let search = $state('')
  // Focus lands in the filter, not on the list: typing is the reason the
  // dialog exists, and a list of hundreds cannot be reached any other way.
  let searchEl = $state<HTMLInputElement | null>(null)

  $effect(() => {
    if (!isOpen) return
    search = ''
    const handle = requestAnimationFrame(() => searchEl?.focus())
    return () => cancelAnimationFrame(handle)
  })

  const filtered = $derived.by(() => {
    const q = search.trim().toLowerCase()
    if (!q) return models
    const terms = q.split(/\s+/).filter(Boolean)
    return models.filter((id) => {
      const haystack = id.toLowerCase()
      return terms.every((term) => haystack.includes(term))
    })
  })

  const groups = $derived.by(() => {
    const map = new Map<string, string[]>()
    for (const id of filtered) {
      const slash = id.indexOf('/')
      const group = slash > 0 ? id.slice(0, slash) : 'other'
      const list = map.get(group)
      if (list) list.push(id)
      else map.set(group, [id])
    }
    return Array.from(map.entries()).sort(([a], [b]) => a.localeCompare(b))
  })

  function pick(id: string) {
    onSelect(id)
    onClose()
  }

  function onKey(e: KeyboardEvent) {
    if (e.key === 'Enter') {
      // Enter takes the single match, which is the point of typing: a filter
      // that narrows to one model should not need a click.
      const only = filtered.length === 1 ? filtered[0] : null
      if (only) {
        e.preventDefault()
        pick(only)
      }
    }
  }
</script>

<Modal {isOpen} {onClose} title="Choose a model" icon="science" size="lg">
  <div class="flex flex-col gap-2.5">
    <div class="relative">
      <span class="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-text-subtle">
        <Icon name="search" size={14} />
      </span>
      <input
        bind:this={searchEl}
        bind:value={search}
        onkeydown={onKey}
        type="search"
        placeholder="Search models or providers (e.g. claude, gpt-5, (high))"
        class="h-9 w-full rounded-[9px] border border-border-subtle bg-surface-2 pl-8 pr-2 text-[12px] text-text-main placeholder:text-text-subtle/70 focus:border-brand-500/60 focus:outline-none"
        aria-label="Search models"
      />
    </div>

    <div class="flex items-center justify-between px-0.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle">
      <span>{filtered.length} of {models.length} models</span>
      {#if selected}<span class="normal-case tracking-normal text-text-muted">current: <code class="font-code">{selected}</code></span>{/if}
    </div>

    <div class="flex max-h-[52vh] min-h-[240px] flex-col gap-3 overflow-y-auto rounded-[10px] border border-border-subtle bg-surface-2 p-2">
      {#if models.length === 0}
        <p class="m-auto text-[12px] text-text-muted">No models published by this gateway.</p>
      {:else if filtered.length === 0}
        <p class="m-auto text-[12px] text-text-muted">No model matches “{search.trim()}”.</p>
      {:else}
        {#each groups as [group, ids] (group)}
          <div class="flex flex-col gap-1">
            <p class="px-1 text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">
              {group} <span class="font-normal normal-case tracking-normal text-text-subtle/70">· {ids.length}</span>
            </p>
            {#each ids as id (id)}
              <button
                type="button"
                onclick={() => pick(id)}
                class="flex w-full cursor-pointer items-center gap-2 rounded-[7px] border px-2 py-1.5 text-left transition-colors {id === selected
                  ? 'border-brand-500/50 bg-accent-soft'
                  : 'border-transparent hover:border-border-subtle hover:bg-surface-3'}"
              >
                <span class="min-w-0 flex-1 truncate font-code text-[11.5px] text-text-main">{id}</span>
                {#if id === selected}
                  <Icon name="check" size={13} class="shrink-0 text-accent" />
                {/if}
              </button>
            {/each}
          </div>
        {/each}
      {/if}
    </div>
  </div>
</Modal>
