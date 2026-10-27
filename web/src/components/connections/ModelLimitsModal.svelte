<script lang="ts">
  /**
   * ModelLimitsModal — the operator's ceiling for one model.
   *
   * The catalog's numbers are a guess for any provider that does not publish
   * them, and a wrong context window is expensive in both directions: too high
   * and the gateway accepts prompts the upstream will refuse, too low and a
   * 1M-token model is budgeted as 128k. This dialog writes an explicit override
   * that outranks the catalog and survives a restart; clearing both fields
   * retires it.
   */
  import Modal from '../../lib/ui/Modal.svelte'
  import Button from '../../lib/ui/Button.svelte'

  interface Props {
    isOpen: boolean
    modelId: string
    modelName?: string
    contextWindow: number
    maxOutput: number
    /** Current capability flags, seeded from the resolved caps. */
    vision?: boolean
    search?: boolean
    reasoning?: boolean
    jailbreak?: boolean
    tools?: boolean
    /** True when these numbers already come from an override. */
    overridden?: boolean
    saving?: boolean
    onClose: () => void
    onSave: (
      contextWindow: number,
      maxOutput: number,
      flags: { vision: boolean; search: boolean; reasoning: boolean; jailbreak: boolean; tools: boolean }
    ) => Promise<void> | void
  }

  let {
    isOpen,
    modelId,
    modelName = '',
    contextWindow,
    maxOutput,
    vision = false,
    search = false,
    reasoning = false,
    jailbreak = false,
    tools = false,
    overridden = false,
    saving = false,
    onClose,
    onSave,
  }: Props = $props()

  let context = $state('')
  let output = $state('')
  let error = $state('')
  let flags = $state({ vision: false, search: false, reasoning: false, jailbreak: false, tools: false })

  // Re-seed whenever the dialog opens for a (different) model: the same
  // component instance serves every row.
  let seededFor = $state('')
  $effect(() => {
    const key = `${modelId}|${contextWindow}|${maxOutput}|${isOpen}`
    if (!isOpen || key === seededFor) return
    seededFor = key
    context = contextWindow > 0 ? String(contextWindow) : ''
    output = maxOutput > 0 ? String(maxOutput) : ''
    flags = { vision, search, reasoning, jailbreak, tools }
    error = ''
  })

  function parse(value: string): number {
    const n = Number(value.replace(/[^0-9]/g, ''))
    return Number.isFinite(n) ? n : 0
  }

  async function submit() {
    const cw = parse(context)
    const max = parse(output)
    if (cw > 0 && max > cw) {
      error = 'Max output cannot exceed the context window.'
      return
    }
    error = ''
    try {
      await onSave(cw, max, { ...flags })
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    }
  }
</script>

<Modal {isOpen} {onClose} title="Model limits" icon="tune" size="sm">
  <div class="flex flex-col gap-4">
    <div class="min-w-0">
      <code class="block truncate rounded-[7px] border border-border-subtle bg-surface-2 px-2 py-1 font-code text-[11px] text-text-main">
        {modelId}
      </code>
      {#if modelName}
        <p class="mt-1 truncate text-[11px] text-text-subtle">{modelName}</p>
      {/if}
    </div>

    <div class="grid grid-cols-2 gap-3">
      <label class="flex flex-col gap-1.5">
        <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Context window</span>
        <input
          type="text"
          inputmode="numeric"
          bind:value={context}
          placeholder="e.g. 200000"
          class="w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2.5 py-2 font-code text-[13px] tabular-nums text-text-main outline-none focus:border-brand-500/60 focus:ring-2 focus:ring-brand-500/15"
          aria-label="Context window in tokens"
        />
      </label>
      <label class="flex flex-col gap-1.5">
        <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Max output</span>
        <input
          type="text"
          inputmode="numeric"
          bind:value={output}
          placeholder="e.g. 32000"
          class="w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2.5 py-2 font-code text-[13px] tabular-nums text-text-main outline-none focus:border-brand-500/60 focus:ring-2 focus:ring-brand-500/15"
          aria-label="Max output in tokens"
        />
      </label>
    </div>

    <div class="flex flex-wrap gap-x-4 gap-y-1.5">
      {#each [
        { key: 'vision', label: 'Vision' },
        { key: 'search', label: 'Web search' },
        { key: 'reasoning', label: 'Reasoning' },
        { key: 'jailbreak', label: 'Uncensored' },
        { key: 'tools', label: 'Tools' },
      ] as flag (flag.key)}
        <label class="inline-flex cursor-pointer items-center gap-1.5 text-[11px] text-text-muted">
          <input
            type="checkbox"
            class="size-3.5 accent-brand-500"
            checked={flags[flag.key as keyof typeof flags]}
            onchange={(e) => (flags = { ...flags, [flag.key]: (e.currentTarget as HTMLInputElement).checked })}
          />
          {flag.label}
        </label>
      {/each}
    </div>

    <p class="text-[11px] leading-relaxed text-text-muted">
      These numbers replace the catalog's for this endpoint — routing, <code class="font-code">/v1/models</code>
      and this page all read them. Leave a field empty to keep the catalog's value for it; clear both to remove
      the override{overridden ? ' (one is active now)' : ''}.
    </p>

    {#if error}
      <p class="text-[11px] text-danger" role="alert">{error}</p>
    {/if}
  </div>

  {#snippet footer()}
    <Button variant="ghost" size="sm" onclick={onClose} disabled={saving}>Cancel</Button>
    <Button variant="primary" size="sm" onclick={submit} loading={saving}>
      Save limits
    </Button>
  {/snippet}
</Modal>
