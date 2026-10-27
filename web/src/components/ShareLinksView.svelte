<script lang="ts">
  /**
   * Share links — enrollment URLs that hand a recipient one key, on their own
   * page. The list is information-first: what the link grants, when it expires,
   * and the actions an operator reaches for (copy, edit, revoke, delete).
   *
   * Edit is the same form as create: loading a link fills the fields, the
   * submit button becomes "Update link", and the backend re-applies the public
   * prefix and syncs every key the link already issued.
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

  let shareLinks = $state<ShareLinkRow[]>([])
  let shareKeys = $state<Array<{ id: string; name: string | null; isActive: number; keyDisplay?: string }>>([])
  let shareKind = $state<'enroll' | 'handoff'>('enroll')
  let shareKeyId = $state('')
  let shareLabel = $state('')
  let shareHours = $state('168')
  let shareModels = $state('')
  let shareRpm = $state(0)
  let shareTpm = $state(0)
  let shareConcurrency = $state(0)
  let shareDailyLimit = $state(0)
  let shareMonthlyLimit = $state(0)
  let shareOneTimeLimit = $state(0)
  let shareModelPrefix = $state('')
  let shareNoteTitle = $state('')
  let shareNoteSubtitle = $state('')
  let shareNoteBody = $state('')
  let shareError = $state('')
  let shareBusy = $state(false)
  let shareCopied = $state('')
  // Non-empty while the form edits an existing link instead of creating one.
  let editingCode = $state('')

  async function loadShareLinks() {
    try {
      const [links, keys] = await Promise.all([api.getShareLinks(), api.getApiKeys()])
      shareLinks = (links.links ?? []) as ShareLinkRow[]
      shareKeys = (keys ?? []).filter((key) => key.isActive !== 0)
      if (!shareKeyId && shareKeys.length > 0) shareKeyId = shareKeys[0].id
    } catch (err) {
      shareError = err instanceof Error ? err.message : String(err)
    }
  }

  onMount(() => {
    void loadShareLinks()
  })

  function formModels(): string[] {
    // Deduped: a repeated line used to reach the page as a keyed-each
    // duplicate and crash the model section.
    return [...new Set(shareModels.split(/[\n,]/).map((m) => m.trim()).filter(Boolean))]
  }

  function resetForm() {
    editingCode = ''
    shareKind = 'enroll'
    shareLabel = ''
    shareHours = '168'
    shareModels = ''
    shareRpm = 0
    shareTpm = 0
    shareConcurrency = 0
    shareDailyLimit = 0
    shareMonthlyLimit = 0
    shareOneTimeLimit = 0
    shareModelPrefix = ''
    shareNoteTitle = ''
    shareNoteSubtitle = ''
    shareNoteBody = ''
    shareError = ''
  }

  async function submitShareLink() {
    if (shareBusy) return
    shareBusy = true
    shareError = ''
    try {
      const hours = Number(shareHours)
      const models = formModels()
      if (editingCode) {
        await api.updateShareLink(editingCode, {
          label: shareLabel.trim(),
          expiresInHours: Number.isFinite(hours) ? hours : 0,
          models,
          rpm: shareRpm,
          tpm: shareTpm,
          concurrency: shareConcurrency,
          dailyLimit: shareDailyLimit,
          monthlyLimit: shareMonthlyLimit,
          oneTimeLimit: shareOneTimeLimit,
          modelPrefix: shareModelPrefix.trim(),
          notes: {
            title: shareNoteTitle.trim(),
            subtitle: shareNoteSubtitle.trim(),
            body: shareNoteBody.trim(),
          },
        })
      } else {
        await api.createShareLink({
          kind: shareKind,
          keyId: shareKind === 'handoff' ? shareKeyId : undefined,
          label: shareLabel.trim(),
          expiresInHours: Number.isFinite(hours) ? hours : 168,
          models,
          rpm: shareRpm,
          tpm: shareTpm,
          concurrency: shareConcurrency,
          dailyLimit: shareDailyLimit,
          monthlyLimit: shareMonthlyLimit,
          oneTimeLimit: shareOneTimeLimit,
          modelPrefix: shareModelPrefix.trim(),
          notes: {
            title: shareNoteTitle.trim(),
            subtitle: shareNoteSubtitle.trim(),
            body: shareNoteBody.trim(),
          },
        })
      }
      resetForm()
      await loadShareLinks()
    } catch (err) {
      shareError = err instanceof Error ? err.message : String(err)
    } finally {
      shareBusy = false
    }
  }

  function editShareLink(link: ShareLinkRow) {
    editingCode = link.code
    shareError = ''
    shareKind = link.kind === 'handoff' ? 'handoff' : 'enroll'
    shareLabel = link.label ?? ''
    // Keep-current is the default while editing: an edit that only touches
    // models must not silently move the expiry.
    shareHours = '0'
    shareModels = (link.models ?? []).join('\n')
    shareRpm = link.rpm ?? 0
    shareTpm = link.tpm ?? 0
    shareConcurrency = link.concurrency ?? 0
    shareDailyLimit = link.dailyLimit ?? 0
    shareMonthlyLimit = link.monthlyLimit ?? 0
    shareOneTimeLimit = link.oneTimeLimit ?? 0
    shareModelPrefix = link.modelPrefix ?? ''
    shareNoteTitle = link.notes?.title ?? ''
    shareNoteSubtitle = link.notes?.subtitle ?? ''
    shareNoteBody = link.notes?.body ?? ''
    document.getElementById('share-form')?.scrollIntoView({ behavior: 'smooth', block: 'start' })
  }

  async function revokeShareLink(code: string) {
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
      if (editingCode === code) resetForm()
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

    <div id="share-form" class="space-y-3">
      {#if editingCode}
        <p class="rounded-[8px] border border-brand-500/25 bg-brand-500/10 px-3 py-1.5 text-[11px] text-brand-500">
          Editing link <span class="font-code">{editingCode}</span> — model changes also apply to keys this link already issued.
        </p>
      {/if}
      <div class="flex flex-wrap items-end gap-2">
        <label class="flex w-[140px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Kind</span>
          <select
            bind:value={shareKind}
            disabled={!!editingCode}
            class="h-8 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none disabled:opacity-60"
            aria-label="Share link kind"
          >
            <option value="enroll">Enrollment</option>
            <option value="handoff">Handoff</option>
          </select>
        </label>
        {#if shareKind === 'handoff'}
          <label class="flex min-w-[180px] flex-1 flex-col gap-1">
            <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Key to reveal</span>
            <select
              bind:value={shareKeyId}
              disabled={!!editingCode}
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
            bind:value={shareLabel}
            placeholder="e.g. Alice's laptop"
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
        <label class="flex w-[150px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Public prefix</span>
          <input
            type="text"
            bind:value={shareModelPrefix}
            placeholder="bansos (optional)"
            title="Hides provider names: each model becomes <prefix>/<model-name> on the share page, and the alias is registered so recipients can call it."
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
        <label class="flex w-[130px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Expires</span>
          <select
            bind:value={shareHours}
            class="h-8 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
            aria-label="Link lifetime"
          >
            {#if editingCode}<option value="0">Keep current</option>{/if}
            <option value="24">24 hours</option>
            <option value="168">7 days</option>
            <option value="720">30 days</option>
          </select>
        </label>
        <label class="flex w-[90px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">RPM</span>
          <input
            type="number" min="0" bind:value={shareRpm} placeholder="0"
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
        <label class="flex w-[90px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">TPM</span>
          <input
            type="number" min="0" bind:value={shareTpm} placeholder="0"
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
        <label class="flex w-[110px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Concurrency</span>
          <input
            type="number" min="0" bind:value={shareConcurrency} placeholder="0"
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
        <label class="flex w-[110px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Daily tokens</span>
          <input
            type="number" min="0" bind:value={shareDailyLimit} placeholder="0"
            title="Token budget per UTC day, enforced by the gateway (0 = unlimited)"
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
        <label class="flex w-[120px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Monthly tokens</span>
          <input
            type="number" min="0" bind:value={shareMonthlyLimit} placeholder="0"
            title="Token budget per calendar month, enforced by the gateway (0 = unlimited)"
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
        <label class="flex w-[130px] flex-col gap-1">
          <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">Lifetime tokens</span>
          <input
            type="number" min="0" bind:value={shareOneTimeLimit} placeholder="0"
            title="Lifetime token budget for every key this link mints (0 = unlimited)"
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
          />
        </label>
      </div>

      <label class="flex flex-col gap-1">
        <span class="text-[10px] font-semibold uppercase tracking-wide text-text-subtle">
          Note to recipients
        </span>
        <input
          type="text"
          bind:value={shareNoteTitle}
          maxlength="120"
          placeholder="Title, e.g. Ground rules"
          class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
        />
        <input
          type="text"
          bind:value={shareNoteSubtitle}
          maxlength="160"
          placeholder="Subtitle, e.g. one key per person"
          class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
        />
        <textarea
          rows="2"
          bind:value={shareNoteBody}
          placeholder="Body shown verbatim on the share page…"
          class="w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 py-1.5 text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
        ></textarea>
      </label>

      {#if shareKind === 'handoff'}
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
          bind:value={shareModels}
          placeholder="ahmuq/river/deepseek-ai/DeepSeek-V4.1-Flash-1017&#10;claude-opus-5-5"
          class="w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px] text-text-main focus:border-brand-500/60 focus:outline-none"
        ></textarea>
      </label>

      <div class="flex items-center gap-2">
        <Button variant="primary" size="sm" onclick={submitShareLink} loading={shareBusy}>
          {editingCode ? 'Update link' : 'Create link'}
        </Button>
        {#if editingCode}
          <Button variant="secondary" size="sm" onclick={resetForm}>Cancel</Button>
        {/if}
      </div>
    </div>

    {#if shareError}
      <p class="text-[11px] text-danger" role="alert">{shareError}</p>
    {/if}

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
              onclick={() => editShareLink(link)}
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
</div>
