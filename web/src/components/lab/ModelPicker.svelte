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
  import { groupModelsByFamily } from '../../lib/modelFamilies'

  interface Props {
    isOpen?: boolean
    onClose?: () => void
    models: string[]
    selected: string
    onSelect: (id: string) => void
  }

  let { isOpen = false, onClose = () => {}, models, selected, onSelect }: Props = $props()

  let search = $state('')
  // Grouped is the default because the catalog is long and the family is what
  // an operator is looking for; raw is there for the case where they already
  // know the exact id and want the list in the order the gateway published.
  let view = $state<'grouped' | 'raw'>('grouped')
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

  // Grouped by model family, not by the first path segment: for a custom
  // provider the first segment is its own prefix, so every lab collapsed into
  // one bucket named after the connection.
  const groups = $derived(groupModelsByFamily(filtered))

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

{#snippet row(id: string, label: string)}
  <button
    type="button"
    onclick={() => pick(id)}
    class="flex w-full cursor-pointer items-center gap-2 rounded-[7px] border px-2 py-1.5 text-left transition-colors {id === selected
      ? 'border-brand-500/50 bg-accent-soft'
      : 'border-transparent hover:border-border-subtle hover:bg-surface-3'}"
  >
    <span class="min-w-0 flex-1 truncate font-code text-[11.5px] text-text-main">{label}</span>
    {#if id === selected}
      <Icon name="check" size={13} class="shrink-0 text-accent" />
    {/if}
  </button>
{/snippet}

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

    <div class="flex flex-wrap items-center justify-between gap-2 px-0.5 text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle">
      <div class="flex items-center gap-2">
        <span>{filtered.length} of {models.length} models</span>
        <div class="inline-flex items-center gap-0.5 rounded-full border border-border-subtle bg-surface-2 p-0.5" role="tablist" aria-label="Model layout">
          <button
            type="button"
            role="tab"
            aria-selected={view === 'grouped'}
            onclick={() => (view = 'grouped')}
            class="cursor-pointer rounded-full px-2.5 py-0.5 text-[10px] font-bold uppercase tracking-[0.08em] transition-colors {view === 'grouped'
              ? 'bg-accent text-accent-fg'
              : 'text-text-muted hover:text-text-main'}"
          >
            Grouped
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={view === 'raw'}
            onclick={() => (view = 'raw')}
            class="cursor-pointer rounded-full px-2.5 py-0.5 text-[10px] font-bold uppercase tracking-[0.08em] transition-colors {view === 'raw'
              ? 'bg-accent text-accent-fg'
              : 'text-text-muted hover:text-text-main'}"
          >
            Raw
          </button>
        </div>
      </div>
      {#if selected}<span class="normal-case tracking-normal text-text-muted">current: <code class="font-code">{selected}</code></span>{/if}
    </div>

    <div class="flex max-h-[52vh] min-h-[240px] flex-col gap-3 overflow-y-auto rounded-[10px] border border-border-subtle bg-surface-2 p-2">
      {#if models.length === 0}
        <p class="m-auto text-[12px] text-text-muted">No models published by this gateway.</p>
      {:else if filtered.length === 0}
        <p class="m-auto text-[12px] text-text-muted">No model matches “{search.trim()}”.</p>
      {:else}
        {#if view === 'raw'}
          <div class="flex flex-col gap-1">
            {#each filtered as id (id)}
              {@render row(id, id)}
            {/each}
          </div>
        {:else}
          {#each groups as group (group.family)}
            <div class="flex flex-col gap-1">
              <p class="px-1 text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">
                {group.family} <span class="font-normal normal-case tracking-normal text-text-subtle/70">· {group.ids.length}</span>
              </p>
              {#each group.ids as id (id)}
                {@render row(id, id)}
              {/each}
            </div>
          {/each}
        {/if}
      {/if}
    </div>
  </div>
</Modal>
