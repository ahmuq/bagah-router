<script lang="ts">
  /**
   * Ban a key: pick a reason and a duration.
   *
   * A ban is the middle ground between Pause and Delete — the row survives (and
   * so does its usage history), the reason is recorded, and the deadline lapses
   * by itself. The duration list mirrors what the route accepts; offering a
   * choice the server would reject is a button that always fails.
   */
  import Modal from '../../lib/ui/Modal.svelte'
  import Button from '../../lib/ui/Button.svelte'
  import Icon from '../../lib/ui/Icon.svelte'
  import type { APIKey } from '../../api/client'

  interface Props {
    isOpen?: boolean
    apiKey?: APIKey | null
    busy?: boolean
    onClose?: () => void
    onConfirm?: (reason: string, durationMinutes: number) => void
  }

  let { isOpen = false, apiKey = null, busy = false, onClose = () => {}, onConfirm = () => {} }: Props = $props()

  /** Whole minutes; 0 is the permanent choice. Mirrors `banDurationChoices`. */
  const DURATIONS: Array<{ minutes: number; label: string }> = [
    { minutes: 60, label: '1 hour' },
    { minutes: 360, label: '6 hours' },
    { minutes: 720, label: '12 hours' },
    { minutes: 1440, label: '1 day' },
    { minutes: 10080, label: '7 days' },
    { minutes: 0, label: 'Permanent' },
  ]

  const REASONS = ['Leaked credential', 'Abuse', 'Suspected resale', 'Payment problem']

  let reason = $state('')
  let duration = $state(60)

  $effect(() => {
    if (isOpen) {
      reason = ''
      // A bare ban is the most reversible one, which is what an operator
      // clicking under pressure should get without reading the list.
      duration = 60
    }
  })

  const valid = $derived(reason.trim().length > 0)

  function submit() {
    if (!valid || busy) return
    onConfirm(reason.trim(), duration)
  }

  const label = $derived(
    apiKey ? apiKey.name || apiKey.keyDisplay || apiKey.id : 'this key',
  )
</script>

<Modal {isOpen} {onClose} title="Ban API key" icon="block" size="md">
  <div class="flex flex-col gap-3">
    <p class="text-[12px] text-text-muted">
      Banning <code class="font-code text-text-main">{label}</code> refuses every request made with it.
      The row and its usage history stay, and the ban lapses on its own if you pick a duration.
    </p>

    <label class="flex flex-col gap-1">
      <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Reason (required)</span>
      <input
        bind:value={reason}
        type="text"
        placeholder="Why is this key being banned?"
        class="h-9 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main placeholder:text-text-subtle/70 focus:border-brand-500/60 focus:outline-none"
        aria-label="Ban reason"
      />
    </label>

    <div class="flex flex-wrap gap-1">
      {#each REASONS as preset (preset)}
        <button
          type="button"
          onclick={() => (reason = preset)}
          class="cursor-pointer rounded-[6px] border border-border-subtle bg-surface-2 px-1.5 py-0.5 text-[10px] text-text-muted hover:border-border hover:text-text-main"
        >
          {preset}
        </button>
      {/each}
    </div>

    <label class="flex flex-col gap-1">
      <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Duration</span>
      <select
        bind:value={duration}
        class="h-9 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
        aria-label="Ban duration"
      >
        {#each DURATIONS as choice (choice.minutes)}
          <option value={choice.minutes}>{choice.label}</option>
        {/each}
      </select>
    </label>

    {#if duration === 0}
      <p class="flex items-start gap-1.5 rounded-[8px] border border-danger/30 bg-danger/10 px-2 py-1.5 text-[11px] text-danger">
        <Icon name="warning" size={13} class="mt-px shrink-0" />
        <span>A permanent ban has no deadline: only an unban lifts it.</span>
      </p>
    {/if}
  </div>

  {#snippet footer()}
    <div class="flex justify-end gap-2">
      <Button variant="secondary" size="sm" onclick={onClose} disabled={busy}>Cancel</Button>
      <Button variant="danger" size="sm" onclick={submit} loading={busy} disabled={!valid}>Ban key</Button>
    </div>
  {/snippet}
</Modal>
