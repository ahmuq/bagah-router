<script lang="ts">
  /**
   * Public enrollment page for /share/<code>.
   *
   * The link carries policy, not a secret: the recipient names a key, the
   * gateway mints it with the link's model allowlist, rate limits and expiry,
   * and the secret is shown once. That is why this page can be public — nothing
   * works unless the operator shared the link, and revoking it stops new keys.
   */
  import { onMount } from 'svelte'
  import Icon from '../lib/ui/Icon.svelte'
  import Button from '../lib/ui/Button.svelte'
  import { api, ApiError } from '../api/client'

  interface Props {
    code: string
  }

  let { code }: Props = $props()

  interface Policy {
    kind: 'enroll' | 'handoff'
    label: string
    expiresAt: string
    baseUrl: string
    models: string[]
    modelInfo?: Record<string, { contextWindow: number; maxOutput: number }>
    rpm: number
    tpm: number
    concurrency: number
    canIssue: boolean
    key?: string
    keyName?: string
  }

  interface Issued {
    key: string
    name: string
    baseUrl: string
    models: string[]
    rpm: number
    tpm: number
    concurrency: number
    expiresAt: string
  }

  let loading = $state(true)
  let error = $state('')
  let policy = $state<Policy | null>(null)
  let name = $state('')

  let issuing = $state(false)
  let issued = $state<Issued | null>(null)
  let revealed = $state(false)
  let copied = $state<'key' | 'curl' | 'base' | ''>('')
  let testing = $state(false)
  let testResult = $state<{ ok: boolean; message: string } | null>(null)
  let stats = $state<{ keys: number; requests: number; promptTokens: number; completionTokens: number; cost: number; lastUsedAt: string } | null>(null)

  async function loadStats() {
    try {
      stats = await api.getShareStats(code)
    } catch {
      stats = null
    }
  }

  function modelLimit(model: string, field: 'contextWindow' | 'maxOutput'): string {
    const info = policy?.modelInfo?.[model]
    const value = info?.[field] ?? 0
    if (!value) return 'n/a'
    return value >= 1_000_000 ? `${(value / 1_000_000).toFixed(1)}M` : `${Math.round(value / 1000)}k`
  }

  const errorCopy: Record<string, string> = {
    link_not_found: 'This share link does not exist. Ask whoever sent it for a new one.',
    link_expired: 'This share link has expired. Ask the operator for a new one.',
    link_revoked: 'This share link was revoked by the operator.',
    link_disabled: "This link's API key is paused. Ask the operator to re-enable it.",
    key_unavailable: 'The key behind this link no longer exists.',
  }

  function describe(err: unknown): string {
    if (err instanceof ApiError) {
      for (const [code, message] of Object.entries(errorCopy)) {
        if (err.message.includes(code)) return message
      }
      return err.message
    }
    return err instanceof Error ? err.message : String(err)
  }

  onMount(async () => {
    try {
      policy = await api.getPublicShareLink(code)
      await loadStats()
      if (policy.kind === 'handoff' && policy.key) {
        issued = {
          key: policy.key,
          name: policy.keyName ?? 'Existing key',
          baseUrl: policy.baseUrl,
          models: policy.models,
          rpm: policy.rpm,
          tpm: policy.tpm,
          concurrency: policy.concurrency,
          expiresAt: policy.expiresAt,
        }
      }
    } catch (err) {
      error = describe(err)
    } finally {
      loading = false
    }
  })

  async function issue() {
    if (!policy || issuing) return
    issuing = true
    error = ''
    try {
      issued = await api.issueShareKey(code, name.trim())
      revealed = true
      await loadStats()
    } catch (err) {
      error = describe(err)
    } finally {
      issuing = false
    }
  }

  async function copy(what: 'key' | 'curl' | 'base', text: string) {
    try {
      await navigator.clipboard.writeText(text)
      copied = what
      setTimeout(() => (copied = ''), 1500)
    } catch {
      // Clipboard can be denied; the value stays selectable on screen.
    }
  }

  const maskedKey = $derived(
    issued ? `${issued.key.slice(0, 6)}${'•'.repeat(Math.max(0, Math.min(24, issued.key.length - 10)))}${issued.key.slice(-4)}` : ''
  )

  const activeModels = $derived(issued?.models ?? policy?.models ?? [])
  const activeRpm = $derived(issued?.rpm ?? policy?.rpm ?? 0)
  const activeTpm = $derived(issued?.tpm ?? policy?.tpm ?? 0)
  const activeConcurrency = $derived(issued?.concurrency ?? policy?.concurrency ?? 0)

  const curlSnippet = $derived(
    issued
      ? `curl ${issued.baseUrl}/v1/chat/completions \\\n  -H "Authorization: Bearer ${issued.key}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"${activeModels[0] ?? '<model>'}","messages":[{"role":"user","content":"hello"}]}'`
      : ''
  )

  async function testConnection() {
    if (!issued || testing) return
    testing = true
    testResult = null
    try {
      const res = await fetch(`${issued.baseUrl}/v1/models`, {
        headers: { Authorization: `Bearer ${issued.key}` },
      })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const body = await res.json()
      const count = Array.isArray(body?.data) ? body.data.length : 0
      testResult = { ok: true, message: `Connected — ${count} model${count === 1 ? '' : 's'} granted.` }
    } catch (err) {
      testResult = { ok: false, message: err instanceof Error ? err.message : String(err) }
    } finally {
      testing = false
    }
  }
</script>

<div class="app-bg" aria-hidden="true"></div>
<div class="relative z-10 flex min-h-dvh items-center justify-center px-4 py-10">
  <div class="w-full max-w-xl rounded-[14px] border border-border-subtle bg-[var(--app-glass-strong)] p-5 shadow-[var(--shadow-popout)] backdrop-blur-xl">
    <div class="flex items-center gap-2.5 border-b border-border-subtle pb-3">
      <div class="grid size-8 place-items-center rounded-[9px] border border-border-subtle bg-surface-2">
        <Icon name="key" size={16} />
      </div>
      <div class="min-w-0">
        <h1 class="text-[14px] font-bold text-text-main">Gateway access</h1>
        <p class="text-[11px] text-text-subtle">{policy?.label ? policy.label : 'Shared enrollment link'}</p>
      </div>
    </div>

    {#if loading}
      <div class="flex items-center justify-center gap-2 py-12 text-[12px] text-text-muted">
        <Icon name="progress_activity" size={16} class="animate-spin" />
        Checking this link…
      </div>
    {:else if !policy}
      <div class="mt-4 rounded-[10px] border border-danger/30 bg-danger/10 px-3 py-2 text-[12px] text-danger" role="alert">
        {error || 'This link is not available.'}
      </div>
    {:else if issued}
      <div class="mt-4 space-y-3 text-[12px]">
        <p class="rounded-[10px] border border-success/30 bg-success/10 px-3 py-2 text-success">
          {policy.kind === 'handoff'
            ? 'This link reveals an existing key. Treat it as the credential it is.'
            : 'Your key was created. Copy it now — the dashboard can reveal it later, but this page will not.'}
        </p>

        {#if stats}
          <div class="grid grid-cols-3 gap-2">
            <div class="rounded-[9px] border border-border-subtle bg-surface-2 p-2">
              <p class="text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Requests</p>
              <p class="font-code text-[12px] font-semibold tabular-nums">{stats.requests}</p>
            </div>
            <div class="rounded-[9px] border border-border-subtle bg-surface-2 p-2">
              <p class="text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Tokens</p>
              <p class="font-code text-[12px] font-semibold tabular-nums">{stats.promptTokens + stats.completionTokens}</p>
            </div>
            <div class="rounded-[9px] border border-border-subtle bg-surface-2 p-2">
              <p class="text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Keys issued</p>
              <p class="font-code text-[12px] font-semibold tabular-nums">{stats.keys}</p>
            </div>
          </div>
        {/if}

        <div>
          <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">API key · {issued.name}</p>
          <div class="mt-1 flex items-center gap-2">
            <code class="min-w-0 flex-1 truncate rounded-[8px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px]">
              {revealed ? issued.key : maskedKey}
            </code>
            <button type="button" onclick={() => (revealed = !revealed)} class="topbar-icon-button" aria-label={revealed ? 'Hide key' : 'Reveal key'}>
              <Icon name={revealed ? 'visibility_off' : 'visibility'} size={15} />
            </button>
            <button type="button" onclick={() => copy('key', issued?.key ?? '')} class="topbar-icon-button" aria-label="Copy key">
              <Icon name={copied === 'key' ? 'check' : 'content_copy'} size={15} />
            </button>
          </div>
        </div>

        <div class="grid gap-2 sm:grid-cols-2">
          <div>
            <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Base URL</p>
            <div class="mt-1 flex items-center gap-2">
              <code class="min-w-0 flex-1 truncate rounded-[8px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px]">{issued.baseUrl}</code>
              <button type="button" onclick={() => copy('base', issued?.baseUrl ?? '')} class="topbar-icon-button" aria-label="Copy base URL">
                <Icon name={copied === 'base' ? 'check' : 'content_copy'} size={15} />
              </button>
            </div>
          </div>
          <div>
            <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Expires</p>
            <p class="mt-1 rounded-[8px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px] text-text-main">
              {issued.expiresAt ? new Date(issued.expiresAt).toLocaleString() : 'Never'}
            </p>
          </div>
        </div>

        <div class="rounded-[10px] border border-border-subtle bg-surface-2">
          <div class="flex items-center justify-between gap-2 border-b border-border-subtle px-3 py-2">
            <span class="font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">curl</span>
            <button type="button" onclick={() => copy('curl', curlSnippet)} class="cursor-pointer text-[10px] font-semibold text-text-muted hover:text-text-main">
              {copied === 'curl' ? 'Copied' : 'Copy'}
            </button>
          </div>
          <pre class="overflow-x-auto px-3 py-2 font-code text-[10px] leading-relaxed text-text-muted">{curlSnippet}</pre>
        </div>

        <div class="flex flex-wrap items-center gap-2 pt-1">
          <button
            type="button"
            onclick={testConnection}
            disabled={testing}
            class="inline-flex cursor-pointer items-center gap-1.5 rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-1.5 text-[11px] font-semibold text-text-main transition-colors hover:bg-surface-3 disabled:opacity-50"
          >
            <Icon name={testing ? 'progress_activity' : 'wifi_tethering'} size={14} class={testing ? 'animate-spin' : ''} />
            {testing ? 'Testing…' : 'Test connection'}
          </button>
          {#if testResult}
            <span class="text-[11px] {testResult.ok ? 'text-success' : 'text-danger'}">{testResult.message}</span>
          {/if}
        </div>
      </div>
    {:else}
      <div class="mt-4 space-y-3 text-[12px]">
        <div class="rounded-[10px] border border-border-subtle bg-surface-2 p-3">
          <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">This link grants</p>
          <ul class="mt-1.5 space-y-1 text-[11px] text-text-muted">
            <li>
              <span class="text-text-main">Models:</span>
              {activeModels.length > 0 ? `${activeModels.length} granted` : 'every model'}
            </li>
            <li>
              <span class="text-text-main">Limits:</span>
              {activeRpm > 0 ? `${activeRpm} req/min` : 'unlimited rpm'} ·
              {activeTpm > 0 ? `${activeTpm} tok/min` : 'unlimited tpm'} ·
              {activeConcurrency > 0 ? `${activeConcurrency} concurrent` : 'unlimited concurrency'}
            </li>
            <li><span class="text-text-main">Expires:</span> {policy.expiresAt ? new Date(policy.expiresAt).toLocaleString() : 'never'}</li>
          </ul>
        </div>

        {#if activeModels.length > 0}
          <div class="flex flex-col gap-1">
            <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Granted models</span>
            <div class="flex flex-col gap-1">
              {#each activeModels as model (model)}
                <div class="flex items-center justify-between gap-2 rounded-[8px] border border-border-subtle bg-surface-2 px-2 py-1.5">
                  <code class="min-w-0 truncate font-code text-[11px] text-text-main">{model}</code>
                  <span class="shrink-0 font-code text-[10px] text-text-subtle">
                    {modelLimit(model, 'contextWindow')} ctx · {modelLimit(model, 'maxOutput')} out
                  </span>
                </div>
              {/each}
            </div>
          </div>
        {/if}

        <label class="flex flex-col gap-1">
          <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Name this key</span>
          <input
            type="text"
            bind:value={name}
            maxlength="64"
            placeholder="e.g. Alice's laptop"
            class="h-9 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2.5 text-[12px] text-text-main placeholder:text-text-subtle/70 focus:border-brand-500/60 focus:outline-none"
            onkeydown={(e) => { if (e.key === 'Enter') void issue() }}
          />
        </label>

        {#if error}
          <p class="text-[11px] text-danger" role="alert">{error}</p>
        {/if}

        <Button variant="primary" size="sm" onclick={issue} loading={issuing} disabled={!policy.canIssue}>
          Create my API key
        </Button>
        <p class="text-[10px] text-text-subtle">
          The key is created on the gateway with the policy above; whoever shared this link can revoke it from their dashboard.
        </p>
      </div>
    {/if}
  </div>
</div>
