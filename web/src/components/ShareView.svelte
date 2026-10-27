<script lang="ts">
  /**
   * Public enrollment page for /share/<code>.
   *
   * The recipient has no dashboard session: the link is the credential. It shows
   * the key once, the gateway base URL, the expiry, and a live check against
   * /v1/models so a broken enrollment fails here instead of in their editor.
   */
  import { onMount } from 'svelte'
  import Icon from '../lib/ui/Icon.svelte'
  import { api, ApiError } from '../api/client'

  interface Props {
    code: string
  }

  let { code }: Props = $props()

  let loading = $state(true)
  let error = $state('')
  let data = $state<{ label: string; expiresAt: string; keyName: string; key: string; baseUrl: string } | null>(null)
  let revealed = $state(false)
  let copied = $state<'key' | 'curl' | 'base' | ''>('')
  let testing = $state(false)
  let testResult = $state<{ ok: boolean; message: string } | null>(null)

  const maskedKey = $derived(data ? `${data.key.slice(0, 6)}${'•'.repeat(Math.max(0, Math.min(24, data.key.length - 10)))}${data.key.slice(-4)}` : '')

  const errorCopy: Record<string, string> = {
    link_not_found: 'This share link does not exist. Ask whoever sent it for a new one.',
    link_expired: 'This share link has expired. Ask the operator for a new one.',
    link_revoked: 'This share link was revoked by the operator.',
    link_disabled: "This link's API key is paused. Ask the operator to re-enable it.",
    key_unavailable: "The key behind this link no longer exists.",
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
      data = await api.getPublicShareLink(code)
    } catch (err) {
      error = describe(err)
    } finally {
      loading = false
    }
  })

  async function copy(what: 'key' | 'curl' | 'base', text: string) {
    try {
      await navigator.clipboard.writeText(text)
      copied = what
      setTimeout(() => (copied = ''), 1500)
    } catch {
      // Clipboard can be denied; the value is still selectable on screen.
    }
  }

  const curlSnippet = $derived(
    data
      ? `curl ${data.baseUrl}/v1/chat/completions \\\n  -H "Authorization: Bearer ${data.key}" \\\n  -H "Content-Type: application/json" \\\n  -d '{"model":"<model>","messages":[{"role":"user","content":"hello"}]}'`
      : ''
  )

  async function testConnection() {
    if (!data || testing) return
    testing = true
    testResult = null
    try {
      const res = await fetch(`${data.baseUrl}/v1/models`, {
        headers: { Authorization: `Bearer ${data.key}` },
      })
      if (!res.ok) throw new Error(`HTTP ${res.status}`)
      const body = await res.json()
      const count = Array.isArray(body?.data) ? body.data.length : 0
      testResult = { ok: true, message: `Connected — ${count} model${count === 1 ? '' : 's'} published.` }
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
        <p class="text-[11px] text-text-subtle">
          {data?.label ? data.label : 'Shared API key enrollment'}
        </p>
      </div>
    </div>

    {#if loading}
      <div class="flex items-center justify-center gap-2 py-12 text-[12px] text-text-muted">
        <Icon name="progress_activity" size={16} class="animate-spin" />
        Checking this link…
      </div>
    {:else if error}
      <div class="mt-4 rounded-[10px] border border-danger/30 bg-danger/10 px-3 py-2 text-[12px] text-danger" role="alert">
        {error}
      </div>
    {:else if data}
      <div class="mt-4 space-y-3 text-[12px]">
        <div>
          <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">API key</p>
          <div class="mt-1 flex items-center gap-2">
            <code class="min-w-0 flex-1 truncate rounded-[8px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px]">
              {revealed ? data.key : maskedKey}
            </code>
            <button
              type="button"
              onclick={() => (revealed = !revealed)}
              class="topbar-icon-button"
              aria-label={revealed ? 'Hide key' : 'Reveal key'}
              title={revealed ? 'Hide key' : 'Reveal key'}
            >
              <Icon name={revealed ? 'visibility_off' : 'visibility'} size={15} />
            </button>
            <button
              type="button"
              onclick={() => copy('key', data?.key ?? '')}
              class="topbar-icon-button"
              aria-label="Copy key"
              title="Copy key"
            >
              <Icon name={copied === 'key' ? 'check' : 'content_copy'} size={15} />
            </button>
          </div>
        </div>

        <div class="grid gap-2 sm:grid-cols-2">
          <div>
            <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Base URL</p>
            <div class="mt-1 flex items-center gap-2">
              <code class="min-w-0 flex-1 truncate rounded-[8px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px]">{data.baseUrl}</code>
              <button type="button" onclick={() => copy('base', data?.baseUrl ?? '')} class="topbar-icon-button" aria-label="Copy base URL">
                <Icon name={copied === 'base' ? 'check' : 'content_copy'} size={15} />
              </button>
            </div>
          </div>
          <div>
            <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Link expires</p>
            <p class="mt-1 rounded-[8px] border border-border-subtle bg-surface-2 px-2 py-1.5 font-code text-[11px] text-text-main">
              {data.expiresAt ? new Date(data.expiresAt).toLocaleString() : 'Never'}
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
    {/if}
  </div>
</div>
