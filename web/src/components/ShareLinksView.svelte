<script lang="ts">
  /**
   * Share links — enrollment URLs that hand a recipient one key, on their own
   * page. The list is information-first: what the link grants, when it expires,
   * and the actions an operator reaches for (copy, edit, revoke, delete).
   *
   * Editing happens in a modal: loading a link into the inline create form
   * turned the page into an edit form and left the list looking like a
   * consequence of it. Create stays on the page; Edit opens its own dialog.
   */
  import { onMount } from 'svelte'
  import Icon from '../lib/ui/Icon.svelte'
  import Card from '../lib/ui/Card.svelte'
  import Button from '../lib/ui/Button.svelte'
  import { api } from '../api/client'

  interface ShareLinkRow {
    code: string
    kind?: string
    label: string
    expiresAt: string
    status: string
    url: string
    models?: string[]
    rpm?: number
    tpm?: number
    concurrency?: number
    dailyLimit?: number
    monthlyLimit?: number
    oneTimeLimit?: number
    modelPrefix?: string
    notes?: { title?: string; subtitle?: string; body?: string }
  }

  interface LinkForm {
    kind: 'enroll' | 'handoff'
    keyId: string
    label: string
    hours: string
    models: string
    rpm: number
    tpm: number
    concurrency: number
    dailyLimit: number
    monthlyLimit: number
    oneTimeLimit: number
    modelPrefix: string
    noteTitle: string
    noteSubtitle: string
    noteBody: string
  }

  function emptyForm(): LinkForm {
    return {
      kind: 'enroll',
      keyId: '',
      label: '',
      hours: '168',
      models: '',
      rpm: 0,
      tpm: 0,
      concurrency: 0,
      dailyLimit: 0,
      monthlyLimit: 0,
      oneTimeLimit: 0,
      modelPrefix: '',
      noteTitle: '',
      noteSubtitle: '',
      noteBody: '',
    }
  }

  let shareLinks = $state<ShareLinkRow[]>([])
  let shareKeys = $state<Array<{ id: string; name: string | null; isActive: number; keyDisplay?: string }>>([])
  let createForm = $state<LinkForm>(emptyForm())
  let editForm = $state<LinkForm>(emptyForm())
  let editOpen = $state(false)
  // The link whose modal is open; its code is what the PUT targets.
  let editingCode = $state('')
  let shareError = $state('')
  let editError = $state('')
  let shareBusy = $state(false)
  let editBusy = $state(false)
  let shareCopied = $state('')

  async function loadShareLinks() {
    try {
      const [links, keys] = await Promise.all([api.getShareLinks(), api.getApiKeys()])
      shareLinks = (links.links ?? []) as ShareLinkRow[]
      shareKeys = (keys ?? []).filter((key) => key.isActive !== 0)
      if (!createForm.keyId && shareKeys.length > 0) createForm.keyId = shareKeys[0].id
    } catch (err) {
      shareError = err instanceof Error ? err.message : String(err)
    }
  }

  onMount(() => {
    void loadShareLinks()
  })

  // Close on Escape, the same affordance every other dialog on the dashboard
  // offers.
  $effect(() => {
    if (!editOpen) return
    const onKey = (event: KeyboardEvent) => {
      if (event.key === 'Escape' && !editBusy) editOpen = false
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  })

  function formModels(form: LinkForm): string[] {
    // Deduped: a repeated line used to reach the page as a keyed-each
    // duplicate and crash the model section.
    return [...new Set(form.models.split(/[\n,]/).map((m) => m.trim()).filter(Boolean))]
  }

  function createPayload(form: LinkForm, creating: boolean) {
    const hours = Number(form.hours)
    const payload = {
      label: form.label.trim(),
      expiresInHours: Number.isFinite(hours) ? hours : creating ? 168 : 0,
      models: formModels(form),
      rpm: form.rpm,
      tpm: form.tpm,
      concurrency: form.concurrency,
      dailyLimit: form.dailyLimit,
      monthlyLimit: form.monthlyLimit,
      oneTimeLimit: form.oneTimeLimit,
      modelPrefix: form.modelPrefix.trim(),
      notes: {
        title: form.noteTitle.trim(),
        subtitle: form.noteSubtitle.trim(),
        body: form.noteBody.trim(),
      },
    }
    return creating
      ? { ...payload, kind: form.kind, keyId: form.kind === 'handoff' ? form.keyId : undefined }
      : payload
  }

  async function submitCreate() {
    if (shareBusy) return
    shareBusy = true
    shareError = ''
    try {
      await api.createShareLink(createPayload(createForm, true))
      createForm = emptyForm()
      if (shareKeys.length > 0) createForm.keyId = shareKeys[0].id
      await loadShareLinks()
    } catch (err) {
      shareError = err instanceof Error ? err.message : String(err)
    } finally {
      shareBusy = false
    }
  }

  function openEdit(link: ShareLinkRow) {
    editError = ''
    editingCode = link.code
    const form = emptyForm()
    form.kind = link.kind === 'handoff' ? 'handoff' : 'enroll'
    form.keyId = ''
    form.label = link.label ?? ''
    // Keep-current is the default while editing: an edit that only touches
    // models must not silently move the expiry.
    form.hours = '0'
    form.models = (link.models ?? []).join('\n')
    form.rpm = link.rpm ?? 0
    form.tpm = link.tpm ?? 0
    form.concurrency = link.concurrency ?? 0
    form.dailyLimit = link.dailyLimit ?? 0
    form.monthlyLimit = link.monthlyLimit ?? 0
    form.oneTimeLimit = link.oneTimeLimit ?? 0
    form.modelPrefix = link.modelPrefix ?? ''
    form.noteTitle = link.notes?.title ?? ''
    form.noteSubtitle = link.notes?.subtitle ?? ''
    form.noteBody = link.notes?.body ?? ''
    editForm = form
    editOpen = true
  }

  async function submitEdit() {
    if (editBusy || !editingCode) return
    editBusy = true
    editError = ''
    try {
      await api.updateShareLink(editingCode, createPayload(editForm, false))
      editOpen = false
      await loadShareLinks()
    } catch (err) {
      editError = err instanceof Error ? err.message : String(err)
    } finally {
      editBusy = false
    }
  }

  async function revokeShareLink(code: string) {
    // Revoking deactivates every key the link minted — and, for a handoff, the
    // revealed key itself. That is a credential going dark, not a label change.
    if (!confirm('Revoke this link? Every key it issued (and the handoff key it reveals) will be deactivated.')) return
    shareError = ''
    try {
      await api.revokeShareLink(code)
      await loadShareLinks()
    } catch (err) {
      shareError = err instanceof Error ? err.message : String(err)
    }
  }

  /** Deletes the link record outright. Keys the link already issued stay
      active — deleting a list entry must not silently kill a credential, so
      the confirm text says so and key revocation remains its own action. */
  async function purgeShareLink(code: string) {
    if (!confirm('Hapus permanen link ini? Key yang sudah diterbitkan tetap aktif sampai kamu revoke sendiri di tab Keys.')) return
    shareError = ''
    try {
      await api.purgeShareLink(code)
      if (editingCode === code) editOpen = false
      await loadShareLinks()
    } catch (err) {
      shareError = err instanceof Error ? err.message : String(err)
    }
  }

  function copyShareUrl(url: string) {
    void navigator.clipboard?.writeText(`${window.location.origin}${url}`)
    shareCopied = url
    setTimeout(() => (shareCopied = ''), 1500)
  }

  function limitLine(link: ShareLinkRow): string {
    const parts = [`${link.rpm ?? 0} rpm`, `${link.tpm ?? 0} tpm`, `${link.concurrency ?? 0} conc`]
    for (const [label, value] of [
      ['day', link.dailyLimit],
      ['month', link.monthlyLimit],
      ['life', link.oneTimeLimit],
    ] as const) {
      if ((value ?? 0) > 0) parts.push(`${value} tok/${label}`)
    }
    return parts.join(' · ')
  }
</script>

{#snippet linkFields(form: LinkForm, isEdit: boolean)}
  <div class="flex flex-wrap items-end gap-2">
    <label class="flex w-[140px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Kind</span>
      <select
        bind:value={form.kind}
        disabled={isEdit}
        class="h-8 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none disabled:opacity-60"
        aria-label="Share link kind"
      >
        <option value="enroll">Enrollment</option>
        <option value="handoff">Handoff</option>
      </select>
    </label>
    {#if form.kind === 'handoff'}
      <label class="flex min-w-[180px] flex-1 flex-col gap-1">
        <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Key to reveal</span>
        <select
          bind:value={form.keyId}
          disabled={isEdit}
          class="h-8 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none disabled:opacity-60"
        >
          {#each shareKeys as key (key.id)}
            <option value={key.id}>{key.name || key.keyDisplay || key.id}</option>
          {/each}
        </select>
      </label>
    {/if}
    <label class="flex w-[180px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Label (optional)</span>
      <input
        type="text"
        bind:value={form.label}
        placeholder="e.g. Alice's laptop"
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
    <label class="flex w-[150px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Public prefix</span>
      <input
        type="text"
        bind:value={form.modelPrefix}
        placeholder="bansos (optional)"
        title="Hides provider names: each model becomes <prefix>/<model-name> on the share page, and the alias is registered so recipients can call it."
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
    <label class="flex w-[130px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Expires</span>
      <select
        bind:value={form.hours}
        class="h-8 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
        aria-label="Link lifetime"
      >
        {#if isEdit}<option value="0">Keep current</option>{/if}
        <option value="24">24 hours</option>
        <option value="168">7 days</option>
        <option value="720">30 days</option>
      </select>
    </label>
    <label class="flex w-[90px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">RPM</span>
      <input
        type="number" min="0" bind:value={form.rpm} placeholder="0"
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
    <label class="flex w-[90px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">TPM</span>
      <input
        type="number" min="0" bind:value={form.tpm} placeholder="0"
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
    <label class="flex w-[110px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Concurrency</span>
      <input
        type="number" min="0" bind:value={form.concurrency} placeholder="0"
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
    <label class="flex w-[110px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Daily tokens</span>
      <input
        type="number" min="0" bind:value={form.dailyLimit} placeholder="0"
        title="Token budget per UTC day, enforced by the gateway (0 = unlimited)"
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
    <label class="flex w-[120px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Monthly tokens</span>
      <input
        type="number" min="0" bind:value={form.monthlyLimit} placeholder="0"
        title="Token budget per calendar month, enforced by the gateway (0 = unlimited)"
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
    <label class="flex w-[130px] flex-col gap-1">
      <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Lifetime tokens</span>
      <input
        type="number" min="0" bind:value={form.oneTimeLimit} placeholder="0"
        title="Lifetime token budget for every key this link mints (0 = unlimited)"
        class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
      />
    </label>
  </div>

  <label class="flex flex-col gap-1">
    <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Note to recipients</span>
    <input
      type="text"
      bind:value={form.noteTitle}
      maxlength="120"
      placeholder="Title, e.g. Ground rules"
      class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
    />
    <input
      type="text"
      bind:value={form.noteSubtitle}
      maxlength="160"
      placeholder="Subtitle, e.g. one key per person"
      class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
    />
    <textarea
      rows="2"
      bind:value={form.noteBody}
      placeholder="Body shown verbatim on the share page…"
      class="w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 py-1.5 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
    ></textarea>
  </label>

  {#if form.kind === 'handoff'}
    <p class="rounded-[8px] border border-border-subtle bg-surface-2 px-3 py-1.5 text-[10px] leading-relaxed text-text-muted">
      A handoff reveals an existing key: the model list below is applied to <em>that key</em>
      (its own allowlist, visible on the Keys page). Limits and expiry shown to recipients are
      the key's own policy, not this link's fields.
    </p>
  {/if}

  <label class="flex flex-col gap-1">
    <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">
      Allowed models <span class="font-normal normal-case text-text-subtle">(empty = every model; prefixes allowed)</span>
    </span>
    <textarea
      rows="3"
      bind:value={form.models}
      placeholder="ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017&#10;claude-opus-5-5"
      class="w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px] text-text-main focus:border-brand-500/60 focus:outline-none"
    ></textarea>
  </label>
{/snippet}

<div class="space-y-4">
  <Card padding="md" class="space-y-4">
    <div class="flex items-center justify-between pb-2 border-b border-border">
      <div class="flex items-center gap-2">
        <Icon name="link" size={16} class="text-brand-500" />
        <h2 class="text-sm font-bold text-text-main">Share links</h2>
      </div>
      <span class="text-[10px] font-mono font-bold px-2 py-0.5 rounded bg-surface-2 text-text-muted border border-border-subtle">
        {shareLinks.length} link{shareLinks.length === 1 ? '' : 's'}
      </span>
    </div>

    <p class="text-[11px] text-text-muted leading-relaxed">
      A share link is an enrollment: whoever opens it mints a key on this gateway's base URL, under
      this policy. Set a public prefix to hide provider names — models appear as
      <code class="font-code">&lt;prefix&gt;/&lt;model&gt;</code> and the alias is registered so recipients can call it.
    </p>

    {#if shareLinks.length === 0}
      <p class="py-4 text-center text-[12px] text-text-muted">No share links yet.</p>
    {:else}
      <div class="flex flex-col gap-1.5">
        {#each shareLinks as link (link.code)}
          <div class="flex flex-wrap items-center gap-2 rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-2">
            <span class="min-w-0 flex-1">
              <span class="block truncate text-[12px] font-semibold text-text-main">
                {link.label || 'Unlabelled link'}
                <span class="ml-1 rounded-[4px] bg-surface-3 px-1 py-0.5 font-code text-[9px] font-semibold uppercase text-text-muted">{link.kind ?? 'enroll'}</span>
                {#if link.modelPrefix}
                  <span class="ml-1 rounded-[4px] bg-brand-500/10 px-1 py-0.5 font-code text-[9px] font-semibold text-brand-500">{link.modelPrefix}/…</span>
                {/if}
              </span>
              <span class="block truncate font-code text-[10px] text-text-subtle">
                {link.models?.length ? link.models.join(', ') : 'all models'} · {limitLine(link)} ·
                expires {link.expiresAt ? new Date(link.expiresAt).toLocaleDateString() : 'never'}
              </span>
            </span>
            <span class="shrink-0 rounded-[5px] px-1.5 py-0.5 text-[10px] font-semibold {link.status === 'active'
              ? 'bg-success/15 text-success'
              : 'bg-danger/15 text-danger'}">{link.status}</span>
            <button
              type="button"
              onclick={() => copyShareUrl(link.url)}
              class="topbar-icon-button"
              aria-label="Copy share URL"
              title="Copy share URL"
            >
              <Icon name={shareCopied === link.url ? 'check' : 'content_copy'} size={15} />
            </button>
            <button
              type="button"
              onclick={() => openEdit(link)}
              class="cursor-pointer rounded-[7px] border border-border px-2 py-1 text-[10px] font-semibold text-text-muted transition-colors hover:border-brand-500/40 hover:text-brand-500"
            >
              Edit
            </button>
            {#if link.status === 'active'}
              <button
                type="button"
                onclick={() => revokeShareLink(link.code)}
                class="cursor-pointer rounded-[7px] border border-danger/30 px-2 py-1 text-[10px] font-semibold text-danger transition-colors hover:bg-danger/10"
              >
                Revoke
              </button>
            {/if}
            <button
              type="button"
              onclick={() => purgeShareLink(link.code)}
              class="cursor-pointer rounded-[7px] border border-border px-2 py-1 text-[10px] font-semibold text-text-muted transition-colors hover:border-danger/40 hover:text-danger"
              title="Hapus permanen link dari daftar (key yang sudah terbit tetap aktif)"
            >
              Hapus
            </button>
          </div>
        {/each}
      </div>
    {/if}
  </Card>

  <Card padding="md" class="space-y-3">
    <div class="flex items-center gap-2 pb-2 border-b border-border">
      <Icon name="link" size={16} class="text-brand-500" />
      <h2 class="text-sm font-bold text-text-main">New share link</h2>
    </div>
    {@render linkFields(createForm, false)}
    <div class="flex items-center gap-2">
      <Button variant="primary" size="sm" onclick={submitCreate} loading={shareBusy}>Create link</Button>
    </div>
    {#if shareError}
      <p class="text-[11px] text-danger" role="alert">{shareError}</p>
    {/if}
  </Card>
</div>

{#if editOpen}
  <div class="fixed inset-0 z-50 flex items-center justify-center p-4">
    <div
      class="absolute inset-0 bg-black/50 backdrop-blur-sm"
      onclick={() => {
        if (!editBusy) editOpen = false
      }}
      onkeydown={(e) => e.key === 'Escape' && !editBusy && (editOpen = false)}
      role="button"
      tabindex="-1"
      aria-label="Close edit dialog"
    ></div>
    <div class="relative z-10 flex max-h-[85vh] w-full max-w-3xl flex-col overflow-hidden rounded-2xl border border-border-subtle bg-surface shadow-2xl">
      <div class="flex items-center justify-between border-b border-border-subtle px-6 py-4 shrink-0">
        <div class="flex items-center gap-2.5">
          <Icon name="link" size={20} class="text-brand-500" />
          <div>
            <h2 class="text-lg font-semibold tracking-tight text-text-main">Edit share link</h2>
            <p class="font-code text-[10px] text-text-subtle">{editingCode}</p>
          </div>
        </div>
        <button
          type="button"
          onclick={() => (editOpen = false)}
          disabled={editBusy}
          class="topbar-icon-button"
          aria-label="Close"
          title="Close"
        >
          <Icon name="close" size={16} />
        </button>
      </div>
      <div class="flex-1 space-y-3 overflow-y-auto p-6 custom-scrollbar">
        {@render linkFields(editForm, true)}
        {#if editError}
          <p class="text-[11px] text-danger" role="alert">{editError}</p>
        {/if}
      </div>
      <div class="flex items-center justify-end gap-2 border-t border-border-subtle px-6 py-3 shrink-0">
        <Button variant="secondary" size="sm" onclick={() => (editOpen = false)} disabled={editBusy}>Cancel</Button>
        <Button variant="primary" size="sm" onclick={submitEdit} loading={editBusy}>Update link</Button>
      </div>
    </div>
  </div>
{/if}
