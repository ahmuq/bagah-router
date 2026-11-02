<script lang="ts">
  /**
   * Public enrollment page for /share/<code>, rebuilt to the reference layout
   * (Cartethyia's share app): a policy hero with the lifetime/daily/monthly
   * quota bars, a Base URL + Your key pair, the operator's notes, a collapsed
   * "Stats & activity" section, and the granted-model cards with a live
   * streaming probe.
   *
   * The link carries policy, not a secret: the recipient names a key, the
   * gateway mints it with the link's model allowlist, limits and expiry, and
   * the secret is shown once. That is why this page can be public — nothing
   * works unless the operator shared the link, and revoking it stops new keys.
   */
  import { onMount } from 'svelte'
  import {
    Bot,
    Brain,
    CheckCircle2,
    Clock,
    Download,
    Eye,
    FlaskConical,
    Globe,
    Home,
    KeyRound,
    Link2,
    StickyNote,
    Wrench,
  } from 'lucide-svelte'
  import Icon from '../lib/ui/Icon.svelte'
  import Button from '../lib/ui/Button.svelte'
  import { api, type PublicShareLink, type ShareFamilyStats } from '../api/client'

  interface Props {
    code: string
  }

  let { code }: Props = $props()

  type SharePolicy = PublicShareLink
  type ShareStats = ShareFamilyStats

  interface Stored {
    key: string
    keyId: string
    name: string
    createdAt: string
  }

  let loading = $state(true)
  let error = $state('')
  let policy = $state<SharePolicy | null>(null)
  let stats = $state<ShareStats | null>(null)
  // A failed stats read must not render as "0 used": the page then shows the
  // quota as untouched when it simply could not look.
  let statsError = $state(false)
  let statsOpen = $state(false)
  let modelView = $state<'raw' | 'grouped'>('raw')

  // The recipient is anonymous, so the dashboard's own settings never load here
  // — and the tab/header fell back to the built-in "9router-go" name on an
  // install the operator had already white-labelled. `/api/branding` exists
  // exactly for that case: three display strings, served before a session.
  let brand = $state<{ appName: string; appLogoUrl: string; browserTitle: string }>({
    appName: '',
    appLogoUrl: '',
    browserTitle: '',
  })
  const brandName = $derived(brand.appName || 'Gateway')

  let nameHint = $state('')
  let issuing = $state(false)
  let issueError = $state('')
  let storageWarning = $state('')
  // The issued key this browser holds. Null until minted or restored — the
  // gateway never reveals an enrollment key twice.
  let secret = $state<Stored | null>(null)
  // Handoff pages reveal the key itself on every visit; no local copy.
  let handoffKey = $state('')
  let copied = $state('')

  // Per-model streaming probe results: TTFT + total, or the HTTP status that
  // refused. State per card survives polls because the map is keyed by model.
  let probing = $state<Set<string>>(new Set())
  let probeResults = $state<Map<string, { ok: boolean; ttftMs?: number; totalMs?: number; status?: number | null }>>(new Map())

  const baseUrl = typeof window === 'undefined' ? '' : window.location.origin

  /**
   * Applies the operator's white-label identity to this page.
   *
   * The share page renders outside the dashboard shell, so nothing else here
   * sets the title or the logo; without this an install named "Cobain" still
   * showed "9router-go" in the tab and a generic key icon in the header.
   */
  async function loadBranding() {
    try {
      const value = await api.getPublicBranding()
      brand = {
        appName: (value.appName || '').trim(),
        appLogoUrl: (value.appLogoUrl || '').trim(),
        browserTitle: (value.browserTitle || '').trim(),
      }
    } catch {
      // The page is still usable unbranded; it must not fail because a
      // settings read did.
      return
    }
    if (typeof document === 'undefined') return
    const name = brand.appName
    document.title = brand.browserTitle || (name ? `${name} - High-Throughput AI Gateway` : 'Gateway')
    if (brand.appLogoUrl) {
      document.querySelectorAll<HTMLLinkElement>('link[rel~="icon"], link[rel="apple-touch-icon"]').forEach((link) => {
        link.href = brand.appLogoUrl
        link.removeAttribute('type')
      })
    }
  }

  function storageKey(): string {
    return `share-key:${code}`
  }

  function readStored(): Stored | null {
    try {
      const raw = localStorage.getItem(storageKey())
      if (!raw) return null
      const parsed = JSON.parse(raw) as Stored
      return parsed?.key ? parsed : null
    } catch {
      return null
    }
  }

  function persistStored(stored: Stored): boolean {
    try {
      localStorage.setItem(storageKey(), JSON.stringify(stored))
      return true
    } catch {
      return false
    }
  }

  const REFUSAL_TITLES: Record<string, string> = {
    link_revoked: 'Key revoked',
    link_expired: 'Link expired',
    link_disabled: 'Key paused',
    link_not_found: 'Link not available',
    key_unavailable: 'Key unavailable',
  }

  function refusalTitle(err: unknown): string {
    const m = err instanceof Error ? err.message : String(err)
    for (const [code, title] of Object.entries(REFUSAL_TITLES)) {
      if (m.includes(code)) return title
    }
    return 'Link not available'
  }

  $effect(() => {
    document.title = policy?.name ? `${policy.name} — Shared access` : 'Shared access'
  })

  onMount(async () => {
    try {
      void loadBranding()
      policy = await api.getPublicShareLink(code)
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
      // Only a definitive refusal may destroy the recipient's only copy of a
      // key the gateway will never reveal twice. A 500/offline keeps it.
      const msg = error.toLowerCase()
      const definitive = msg.includes('link_not_found') || msg.includes('link_revoked') || msg.includes('link_expired')
      if (definitive) {
        try {
          localStorage.removeItem(storageKey())
        } catch {
          // storage unavailable: nothing to clean up
        }
      }
      loading = false
      return
    }
    if (policy.kind === 'handoff' && policy.key) {
      handoffKey = policy.key
    } else if (policy.kind === 'enroll') {
      const stored = readStored()
      if (stored) secret = stored
      else storageWarning = ''
    }
    loading = false
    await refreshStats()
  })

  async function refreshStats() {
    try {
      stats = await api.getShareStats(code)
      statsError = false
    } catch {
      statsError = true
    }
  }

  // Pause while the tab is hidden: a background page polling a full-family
  // scan every 10s on a 1 vCPU box is a cost nobody asked for. The interval is
  // cleared when the component goes away.
  const statsTimer = setInterval(() => {
    if (typeof document !== 'undefined' && document.hidden) return
    void refreshStats()
  }, 10_000)
  $effect(() => () => clearInterval(statsTimer))

  async function issue() {
    if (!policy || issuing) return
    issuing = true
    issueError = ''
    storageWarning = ''
    try {
      const res = await api.issueShareKey(code, nameHint.trim())
      const stored: Stored = { key: res.key, keyId: res.keyId ?? res.id, name: res.name, createdAt: res.createdAt ?? new Date().toISOString() }
      if (persistStored(stored)) {
        secret = stored
      } else {
        secret = stored
        storageWarning = 'Your key was issued, but this browser could not save it. Copy it now: refreshing will not restore it.'
      }
    } catch (err) {
      issueError = err instanceof Error ? err.message : String(err)
    } finally {
      issuing = false
      void refreshStats()
    }
  }

  function copy(what: string, text: string) {
    void navigator.clipboard?.writeText(text).then(
      () => {
        copied = what
        setTimeout(() => (copied = ''), 1500)
      },
      () => undefined
    )
  }

  // A link may list the same model twice (the create form accepted free-text
  // lines); a keyed each throws on duplicate keys and took the page down.
  const activeModels = $derived([...new Set(policy?.models ?? [])])
  const activeKey = $derived(policy?.kind === 'handoff' ? handoffKey : (secret?.key ?? ''))
  const rpm = $derived(policy?.requestsPerMinute ?? policy?.rpm ?? 0)
  const tpm = $derived(policy?.tpm ?? 0)
  const concurrency = $derived(policy?.maxConcurrentRequests ?? policy?.concurrency ?? 0)

  interface QuotaRow {
    label: string
    used: number
    limit: number | null
  }
  const quotaRows = $derived.by((): QuotaRow[] => [
    { label: 'Lifetime', used: stats?.totals?.totalTokens ?? 0, limit: (policy?.oneTimeLimit ?? 0) > 0 ? (policy?.oneTimeLimit ?? 0) : null },
    { label: 'Daily', used: stats?.totals?.todayTokens ?? 0, limit: (policy?.dailyLimit ?? 0) > 0 ? (policy?.dailyLimit ?? 0) : null },
    { label: 'Monthly', used: stats?.totals?.monthTokens ?? 0, limit: (policy?.monthlyLimit ?? 0) > 0 ? (policy?.monthlyLimit ?? 0) : null },
  ])

  const hourly = $derived(stats?.hourly ?? [])
  const maxHourly = $derived(Math.max(1, ...(stats?.hourly ?? []).map((h) => h.tokens)))
  const topModels = $derived((stats?.models ?? []).slice().sort((a, b) => b.tokens - a.tokens).slice(0, 8))
  const topIps = $derived((stats?.clientIps ?? []).slice().sort((a, b) => b.tokens - a.tokens).slice(0, 8))

  function fmtTok(value: number | undefined | null): string {
    const v = value ?? 0
    if (v >= 1_000_000) return `${(v / 1_000_000).toFixed(1)}M`
    if (v >= 1_000) return `${(v / 1_000).toFixed(v >= 100_000 ? 0 : 1)}k`
    return v.toLocaleString()
  }
  function fmtCount(value: number | undefined | null): string {
    return Math.max(0, Math.round(value ?? 0)).toLocaleString()
  }

  const modelGroups = $derived.by(() => {
    const groups = new Map<string, string[]>()
    for (const model of activeModels) {
      const slash = model.indexOf('/')
      const provider = slash > 0 ? model.slice(0, slash) : 'Other'
      const list = groups.get(provider) ?? []
      list.push(model)
      groups.set(provider, list)
    }
    return [...groups].sort((a, b) => a[0].localeCompare(b[0]))
  })

  const notesVisible = $derived.by(() => {
    const n = policy?.notes
    return Boolean(n && (n.title || n.subtitle || n.body))
  })

  async function probeModel(model: string) {
    if (probing.has(model)) return
    if (!activeKey) {
      document.getElementById('api-key-panel')?.scrollIntoView({ behavior: 'smooth', block: 'center' })
      return
    }
    probing = new Set(probing).add(model)
    const startedAt = performance.now()
    let firstByteAt: number | null = null
    try {
      const response = await fetch(`${baseUrl}/v1/chat/completions`, {
        method: 'POST',
        headers: {
          Authorization: `Bearer ${activeKey}`,
          'Content-Type': 'application/json',
          Accept: 'text/event-stream',
        },
        body: JSON.stringify({
          model,
          messages: [{ role: 'user', content: 'Reply with exactly: OK' }],
          stream: true,
          max_tokens: 16,
        }),
        cache: 'no-store',
        referrerPolicy: 'no-referrer',
      })
      if (!response.ok || !response.body) {
        probeResults = new Map(probeResults).set(model, { ok: false, status: response.status })
        return
      }
      const reader = response.body.getReader()
      try {
        for (;;) {
          const chunk = await reader.read()
          if (chunk.value && chunk.value.byteLength > 0 && firstByteAt === null) firstByteAt = performance.now()
          if (chunk.done) break
        }
      } finally {
        reader.releaseLock()
      }
      const totalMs = Math.round(performance.now() - startedAt)
      const ttftMs = Math.round((firstByteAt ?? performance.now()) - startedAt)
      probeResults = new Map(probeResults).set(model, { ok: true, ttftMs, totalMs })
    } catch (err) {
      probeResults = new Map(probeResults).set(model, { ok: false, status: null })
    } finally {
      const next = new Set(probing)
      next.delete(model)
      probing = next
   }
  }

  function timeAgoShort(iso: string): string {
    const then = new Date(iso).getTime()
    if (!Number.isFinite(then)) return '—'
    const seconds = Math.max(0, Math.round((Date.now() - then) / 1000))
    if (seconds < 60) return 'just now'
    const minutes = Math.round(seconds / 60)
    if (minutes < 60) return `${minutes} min ago`
    const hours = Math.round(minutes / 60)
    if (hours < 24) return `${hours} h ago`
    return new Date(iso).toLocaleDateString()
  }

  function downloadKey() {
    if (!activeKey) return
    const blob = new Blob([`Gateway API key\n\n${activeKey}\n\nKeep this secret.\n`], { type: 'text/plain;charset=utf-8' })
    const url = URL.createObjectURL(blob)
    const a = document.createElement('a')
    a.href = url
    a.download = 'gateway-api-key.txt'
    a.click()
    URL.revokeObjectURL(url)
  }
</script>

{#snippet modelCard(model: string, label: string)}
  {@const info = policy?.modelInfo?.[model]}
  {@const result = probeResults.get(model)}
  <div class="flex min-w-0 flex-col gap-2.5 rounded-[12px] border border-border-subtle bg-surface-2 p-3">
    <div class="flex min-w-0 items-start gap-2">
      <span class="inline-flex size-9 shrink-0 items-center justify-center rounded-[9px] bg-purple-500/10 text-purple-500" aria-hidden="true">
        <Bot size={14} />
      </span>
      <span class="min-w-0 flex-1 truncate font-code text-[12px] font-semibold text-text-main" title={model}>{label}</span>
    </div>
    <div class="flex min-w-0 items-center gap-1.5 text-[10px] text-text-muted">
      <span class="inline-flex gap-1">
        {#if info?.reasoning}<span title="Reasoning" aria-label="Reasoning" class="text-purple-500"><Brain size={12} /></span>{/if}
        {#if info?.capabilities?.input?.includes('image')}<span title="Vision" aria-label="Vision" class="text-brand-500"><Eye size={12} /></span>{/if}
        {#if info?.toolCall}<span title="Tool calling" aria-label="Tool calling" class="text-orange-500"><Wrench size={12} /></span>{/if}
        {#if info?.webSearch}<span title="Web search" aria-label="Web search" class="text-teal-500"><Globe size={12} /></span>{/if}
      </span>
      <span class="min-w-0 truncate">
        {#if info?.contextLength}{fmtTok(info.contextLength)} ctx{:else}<span title="Limits unpublished for this model">n/a ctx</span>{/if}
        ·
        {#if info?.maxOutputTokens}{fmtTok(info.maxOutputTokens)} out{:else}<span title="Limits unpublished for this model">n/a out</span>{/if}
      </span>
    </div>
    {#if result?.ok}
      <div class="flex flex-wrap items-center gap-4 font-code text-[10px] text-text-muted" role="status">
        <strong class="font-sans font-semibold text-success">OK</strong>
        <span>TTFT {result.ttftMs} ms</span>
        <span>Done {result.totalMs} ms</span>
      </div>
    {/if}
    <div class="mt-auto grid min-w-0 grid-cols-2 items-center gap-3 [&>*]:w-full [&>*]:min-w-0">
      {#if activeKey}
        <Button
          variant="outline"
          size="sm"
          onclick={() => void probeModel(model)}
          disabled={probing.has(model)}
          title={result?.ok
            ? `Last test passed in ${result.totalMs} ms — click to re-test`
            : result
              ? `Last test failed${result.status ? ` with HTTP ${result.status}` : ''} — click to re-test`
              : 'Test this model using the shared API key'}
        >
          {#if result?.ok}<CheckCircle2 size={13} class="text-success" />
          {:else if probing.has(model)}<span class="animate-pulse"><FlaskConical size={13} /></span>
          {:else}<FlaskConical size={13} />{/if}
          {probing.has(model) ? 'Testing…' : result?.ok ? `Done ${result.totalMs}ms` : result ? `Failed${result.status ? ` ${result.status}` : ''}` : 'Test'}
        </Button>
      {/if}
      <Button variant="outline" size="sm" onclick={() => copy(`model:${model}`, model)}>
        {copied === `model:${model}` ? 'Copied' : 'Copy'}
      </Button>
    </div>
  </div>
{/snippet}

<div class="app-bg" aria-hidden="true"></div>
<div class="relative z-10 min-h-dvh">
  <header class="sticky top-0 z-20 border-b border-border-subtle bg-[var(--app-glass-strong)] backdrop-blur-xl ">
    <div class="mx-auto flex w-full max-w-5xl items-center justify-between gap-4 px-5 py-3">
      <div class="flex min-w-0 items-center gap-3">
        {#if brand.appLogoUrl}
          <img
            src={brand.appLogoUrl}
            alt={brandName}
            class="size-9 shrink-0 rounded-[10px] border border-border-subtle object-cover"
          />
        {:else}
          <span class="grid size-9 shrink-0 place-items-center overflow-hidden rounded-[10px] border border-border-subtle bg-accent-soft text-accent">
            <KeyRound size={15} />
          </span>
        {/if}
        <div class="flex min-w-0 flex-col">
          <b class="truncate font-head text-[15px] font-bold tracking-tight text-text-main">{brandName}</b>
          {#if policy?.name}
            <span class="truncate text-[10px] text-text-subtle">{policy.name}</span>
          {/if}
        </div>
      </div>
      <a
        href="/"
        class="inline-flex shrink-0 items-center gap-2 rounded-full border border-border-subtle bg-surface-2 px-4 py-1.5 text-[11px] font-semibold text-text-muted no-underline transition-colors hover:border-border hover:text-text-main"
      >
        <Home size={13} /> Home
      </a>
    </div>
  </header>

  <main class="mx-auto flex w-full max-w-5xl flex-col gap-6 px-5 py-8">
    {#if loading}
      <div class="flex items-center justify-center gap-2 py-16 text-[12px] text-text-muted">
        <Icon name="progress_activity" size={16} class="animate-spin" />
        Loading enrollment policy…
      </div>
    {:else if !policy}
      <div class="rounded-[14px] border border-danger/30 bg-danger/10 p-5" role="alert">
        <p class="font-head text-[15px] font-bold text-danger">{refusalTitle(error)}</p>
        <p class="mt-1 text-[12px] text-text-muted">{error || 'This link is not available.'}</p>
        <button type="button" onclick={() => location.reload()} class="mt-3 cursor-pointer text-[11px] font-semibold text-brand-500 hover:underline">
          Retry
        </button>
      </div>
    {:else}
      <!-- Policy hero: what this link grants, and the quota bars against the real ledger -->
      <section class="rounded-[14px] border border-border-subtle bg-surface p-6 shadow-[var(--shadow-card)]">
        <p class="inline-flex items-center gap-2 font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-muted">
          {#if policy.kind === 'handoff'}<KeyRound size={13} />{:else}<Link2 size={13} />{/if}
          Shared access / {policy.kind === 'handoff' ? 'Key' : 'Enrollment'}
        </p>
        <h1 class="mt-2 font-head text-[22px] font-bold text-text-main">{policy.name || policy.label || 'Shared API access'}</h1>
        {#if policy.kind === 'handoff'}
          <p class="mt-2 max-w-2xl text-[12px] leading-relaxed text-text-muted">
            The API key for this gateway, provided through a share link. It is subject to the limits below.
          </p>
        {/if}
        {#if policy.expiresAt}
          <span class="mt-3 inline-flex items-center gap-1.5 rounded-full border border-border-subtle bg-surface-2 px-2.5 py-1 font-code text-[10px] text-text-muted">
            <Clock size={12} />
            Link expires {new Date(policy.expiresAt).toLocaleString()}
          </span>
        {/if}

        <!-- Quota: family totals against the link's windows. A limited row lays
             a red "used" fill over a green track; a row without a limit stays
             green with no fill — headroom, not a ceiling. -->
        <div class="mt-5 flex flex-col gap-5 border-t border-border-subtle pt-5">
          {#each quotaRows as row (row.label)}
            {@const limited = row.limit !== null && row.limit > 0}
            {@const ratio = limited ? Math.min(1, row.used / (row.limit ?? 1)) : 0}
            <div class="flex items-center gap-5 max-sm:flex-col max-sm:items-stretch max-sm:gap-2">
              <span class="w-20 shrink-0 font-code text-[10px] uppercase tracking-[0.08em] text-text-muted max-sm:w-auto">{row.label}</span>
              <div class="relative h-3.5 min-w-0 flex-1 overflow-hidden rounded-[5px] bg-success/25 max-sm:flex-none">
                {#if limited}
                  <div class="absolute inset-y-0 left-0 rounded-[5px] bg-danger" style="width: {Math.round(ratio * 100)}%"></div>
                {/if}
              </div>
              <span class="w-44 shrink-0 text-right font-code text-[10px] tabular-nums {limited && ratio >= 1 ? 'text-danger' : 'text-text-muted'}">
                {#if statsError && !stats}
                  usage unavailable
                {:else}
                  {fmtTok(row.used)}{limited ? ` / ${fmtTok(row.limit)} tokens` : ' tokens · unlimited'}
                {/if}
              </span>
            </div>
          {/each}
          <div class="flex flex-wrap items-center gap-2 border-t border-border-subtle pt-4">
            <span class="font-code text-[10px] uppercase tracking-[0.08em] text-text-muted">Rate limits</span>
            <span class="rounded-full border border-border-subtle bg-surface-2 px-2.5 py-1 font-code text-[10px] text-text-muted">
              <Globe size={11} class="mr-1 inline" />{rpm > 0 ? `${rpm} req/min` : 'rpm unlimited'}
            </span>
            <span class="rounded-full border border-border-subtle bg-surface-2 px-2.5 py-1 font-code text-[10px] text-text-muted">
              {tpm > 0 ? `${fmtTok(tpm)} tok/min` : 'tpm unlimited'}
            </span>
            <span class="rounded-full border border-border-subtle bg-surface-2 px-2.5 py-1 font-code text-[10px] text-text-muted">
              {concurrency > 0 ? `max ${concurrency} concurrent` : 'concurrency unlimited'}
            </span>
          </div>
        </div>
      </section>

      <div class="grid grid-cols-1 gap-6 md:grid-cols-2">
        <!-- Base URL: the browser knows the origin — a tunnel, a reverse proxy
             or a public domain all read correctly without server config. -->
        <section class="flex min-w-0 flex-col items-start gap-4 rounded-[14px] border border-border-subtle bg-surface p-5 shadow-[var(--shadow-card)]">
          <h2 class="inline-flex items-center gap-2 font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-muted">
            <Globe size={13} /> Base URL
          </h2>
          <div class="flex w-full min-w-0 items-center gap-3">
            <code class="min-w-0 flex-1 truncate rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-2.5 font-code text-[12px] text-text-main">
              {baseUrl}/v1
            </code>
            <Button variant="outline" size="sm" onclick={() => copy('base', `${baseUrl}/v1`)}>
              {copied === 'base' ? 'Copied' : 'Copy URL'}
            </Button>
          </div>
          <p class="text-[11px] leading-relaxed text-text-muted">
            Point your SDK here — Opencode, Claude Code, Droid, Kilo, and any OpenAI-compatible CLI.
          </p>
        </section>

        <!-- Your key: minted once for enrollment, revealed for handoff -->
        <section id="api-key-panel" class="flex min-w-0 flex-col items-start gap-4 rounded-[14px] border border-border-subtle bg-surface p-5 shadow-[var(--shadow-card)]">
          <h2 class="inline-flex items-center gap-2 font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-muted">
            <KeyRound size={13} /> Your API key
          </h2>

          {#if policy.kind === 'handoff'}
            {#if handoffKey}
              <div class="flex w-full min-w-0 flex-col gap-3" role="status">
                <p class="font-code text-[10px] font-bold uppercase tracking-[0.08em] text-orange-500">Revealed by the link owner</p>
                <code class="block w-full break-all rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-2.5 font-code text-[12px] text-text-main select-all">{handoffKey}</code>
                <div class="flex flex-wrap items-center gap-3">
                  <Button variant="primary" size="sm" onclick={() => copy('key', handoffKey)}>
                    <Download size={13} /> {copied === 'key' ? 'Copied' : 'Copy key'}
                  </Button>
                  <Button variant="outline" size="sm" onclick={downloadKey}>Save this key</Button>
                  {#if policy.keyPrefix}<span class="font-code text-[10px] text-text-subtle">Prefix {policy.keyPrefix}</span>{/if}
                </div>
                <p class="text-[11px] leading-relaxed text-text-muted">
                  This link reveals the key itself, so anyone holding the URL can read it. Keep the URL private; the link owner regenerates it to replace this key.
                </p>
              </div>
            {:else}
              <p class="text-[11px] text-text-muted">This link can no longer reveal its key. Ask the link owner to regenerate it.</p>
            {/if}
          {:else if secret}
            <div class="flex w-full min-w-0 flex-col gap-3" role="status">
              <p class="font-code text-[10px] font-bold uppercase tracking-[0.08em] text-orange-500">Generated once · copy and keep it</p>
              <code class="block w-full break-all rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-2.5 font-code text-[12px] text-text-main select-all">{secret.key}</code>
              <div class="flex flex-wrap items-center gap-3">
                <Button variant="primary" size="sm" onclick={() => copy('key', secret?.key ?? '')}>
                  {copied === 'key' ? 'Copied' : 'Copy key'}
                </Button>
                <Button variant="outline" size="sm" onclick={downloadKey}>Save this key</Button>
                {#if secret.keyId}<span class="font-code text-[10px] text-text-subtle">Key ID {secret.keyId.slice(0, 12)}…</span>{/if}
              </div>
              <p class="text-[11px] leading-relaxed text-text-muted">
                Saved in this browser while this enrollment link remains valid. It is not shown again from another browser, and an expired, revoked, or unavailable link does not restore a local copy.
              </p>
            </div>
          {:else}
            {#if policy.canIssue}
              <p class="text-[11px] text-text-muted">Issue a personal key to use the shared endpoint.</p>
              <label class="flex w-full flex-col gap-1.5">
                <span class="font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-muted">Your name</span>
                <input
                  type="text"
                  bind:value={nameHint}
                  maxlength="20"
                  autocomplete="nickname"
                  placeholder="e.g. Alexa"
                  class="h-10 w-full rounded-[10px] border border-border-subtle bg-surface-2 px-3 text-[13px] text-text-main placeholder:text-text-subtle/70 focus:border-brand-500/60 focus:outline-none"
                />
                <span class="text-[10px] leading-relaxed text-text-subtle">Shown on your key (best kept short) — the gateway appends its own code.</span>
              </label>
              <Button variant="primary" size="sm" onclick={issue} loading={issuing} disabled={issuing || !nameHint.trim()}>
                {issuing ? 'Generating…' : 'Generate API key'}
              </Button>
            {/if}
            {#if !policy.canIssue && !secret}
              <p class="w-full rounded-[9px] border border-orange-500/25 bg-orange-500/10 px-3 py-2.5 text-[11px] text-orange-500" role="status">
                {issueError || 'This enrollment link is not currently accepting key requests.'}
              </p>
            {/if}
            {#if issueError && policy.canIssue}
              <p class="text-[11px] text-danger" role="alert">{issueError}</p>
            {/if}
          {/if}
          {#if storageWarning}
            <p class="w-full text-[11px] text-amber-600 dark:text-amber-400" role="alert">{storageWarning}</p>
          {/if}
        </section>
      </div>

      {#if notesVisible}
        <section class="rounded-[14px] border border-border-subtle bg-surface p-5 shadow-[var(--shadow-card)]">
          <h2 class="inline-flex items-center gap-2 font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-muted">
            <StickyNote size={13} /> Notes
          </h2>
          {#if policy?.notes?.title}<h3 class="mt-4 font-head text-[16px] font-bold text-text-main">{policy.notes.title}</h3>{/if}
          {#if policy?.notes?.subtitle}<p class="mt-2 text-[12px] font-semibold text-text-muted">{policy.notes.subtitle}</p>{/if}
          {#if policy?.notes?.body}<p class="mt-3 whitespace-pre-wrap text-[13px] leading-relaxed text-text-muted">{policy.notes.body}</p>{/if}
        </section>
      {/if}

      <!-- Stats & activity: the evidence behind the quota. Collapsed — the
           page's job is to hand out a key, not to report on it. -->
      <section class="rounded-[14px] border border-border-subtle bg-surface shadow-[var(--shadow-card)]">
        <button
          type="button"
          onclick={() => (statsOpen = !statsOpen)}
          aria-expanded={statsOpen}
          class="flex w-full cursor-pointer items-center justify-between gap-4 px-5 py-4 text-left"
        >
          <span class="font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-muted">Stats & activity</span>
          <span class="flex items-center gap-2 text-[10px] text-text-subtle">
            {fmtCount(stats?.totals?.requests)} requests
            <span class="inline-block transition-transform {statsOpen ? 'rotate-180' : ''}"><Icon name="expand_more" size={16} /></span>
          </span>
        </button>
        {#if statsOpen}
          <div class="border-t border-border-subtle px-5 pb-5 pt-4">
            <div class="grid grid-cols-2 gap-3 sm:grid-cols-4">
              <div class="rounded-[10px] border border-border-subtle bg-surface-2 p-3">
                <p class="font-code text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Requests</p>
                <p class="font-code text-[15px] font-bold tabular-nums text-text-main">{fmtCount(stats?.totals?.requests)}</p>
                <p class="text-[9px] text-text-subtle">{fmtCount(stats?.totals?.lastHourRequests)} last hour</p>
              </div>
              <div class="rounded-[10px] border border-border-subtle bg-surface-2 p-3">
                <p class="font-code text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Tokens</p>
                <p class="font-code text-[15px] font-bold tabular-nums text-text-main">{fmtTok(stats?.totals?.totalTokens)}</p>
                <p class="text-[9px] text-text-subtle">{fmtTok(stats?.totals?.todayTokens)} today</p>
              </div>
              <div class="rounded-[10px] border border-border-subtle bg-surface-2 p-3">
                <p class="font-code text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Errors</p>
                <p class="font-code text-[15px] font-bold tabular-nums {(stats?.totals?.errors ?? 0) > 0 ? 'text-danger' : 'text-text-main'}">{fmtCount(stats?.totals?.errors)}</p>
                <p class="text-[9px] text-text-subtle">{fmtTok(stats?.totals?.monthTokens)} tokens this month</p>
              </div>
              <div class="rounded-[10px] border border-border-subtle bg-surface-2 p-3">
                <p class="font-code text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Recipients</p>
                <p class="font-code text-[15px] font-bold tabular-nums text-text-main">{fmtCount(stats?.recipients?.total)}</p>
                <p class="text-[9px] text-text-subtle">{fmtCount(stats?.recipients?.active)} active 24h</p>
              </div>
            </div>

            {#if hourly.length > 0}
              <p class="mt-4 font-code text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Last 24 hours · tokens</p>
              <div class="mt-2 flex h-20 items-end gap-1">
                {#each hourly as point (point.hour)}
                  <div class="group relative min-w-0 flex-1" title="{new Date(point.hour).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })} — {fmtCount(point.requests)} req · {fmtTok(point.tokens)} tok">
                    <div
                      class="w-full rounded-t-[3px] {point.tokens > 0 ? 'bg-accent' : 'bg-surface-3'}"
                      style="height: {point.tokens > 0 ? Math.max(4, (point.tokens / maxHourly) * 74) : 3}px"
                    ></div>
                  </div>
                {/each}
              </div>
            {/if}

            {#if topModels.length > 0}
              <p class="mt-4 font-code text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Top models</p>
              <table class="mt-2 w-full border-collapse text-[11px]">
                <thead>
                  <tr class="border-b border-border-subtle font-code text-[9px] uppercase tracking-[0.08em] text-text-subtle">
                    <th class="w-6 px-2 py-1.5 text-left font-bold">#</th>
                    <th class="px-2 py-1.5 text-left font-bold">Model</th>
                    <th class="px-2 py-1.5 text-right font-bold">Requests</th>
                    <th class="px-2 py-1.5 text-right font-bold">Tokens</th>
                  </tr>
                </thead>
                <tbody class="font-code text-text-muted">
                  {#each topModels as row, index (row.modelId)}
                    <tr class="border-b border-border-subtle/50">
                      <td class="px-2 py-1.5 text-[10px] text-text-subtle">{index + 1}</td>
                      <td class="max-w-[260px] truncate px-2 py-1.5 font-mono text-text-main" title={row.modelId}>{row.modelId}</td>
                      <td class="px-2 py-1.5 text-right tabular-nums">{fmtCount(row.requests)}</td>
                      <td class="px-2 py-1.5 text-right tabular-nums">{fmtTok(row.tokens)}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            {/if}

                        {#if topIps.length > 0}
              <p class="mt-4 font-code text-[9px] font-bold uppercase tracking-[0.08em] text-text-subtle">Client IPs</p>
              <table class="mt-2 w-full border-collapse text-[11px]">
                <thead>
                  <tr class="border-b border-border-subtle font-code text-[9px] uppercase tracking-[0.08em] text-text-subtle">
                    <th class="px-2 py-1.5 text-left font-bold">Address</th>
                    <th class="px-2 py-1.5 text-left font-bold">Client</th>
                    <th class="px-2 py-1.5 text-right font-bold">Requests</th>
                    <th class="px-2 py-1.5 text-right font-bold">Tokens</th>
                    <th class="px-2 py-1.5 text-right font-bold">Last seen</th>
                  </tr>
                </thead>
                <tbody class="font-code text-text-muted">
                  {#each topIps as row (row.ip)}
                    <tr class="border-b border-border-subtle/50">
                      <td class="px-2 py-1.5 font-mono text-text-main">{row.ip}</td>
                      <td class="px-2 py-1.5">
                        <span
                          class="inline-block max-w-full truncate rounded-full border border-border-subtle bg-surface-2 px-2 py-px font-code text-[9px] {row.clientType
                            ? 'text-text-muted'
                            : 'italic text-text-subtle'}"
                        >
                          {row.clientType || 'unknown'}
                        </span>
                      </td>
                      <td class="px-2 py-1.5 text-right tabular-nums">{fmtCount(row.requests)}</td>
                      <td class="px-2 py-1.5 text-right tabular-nums">{fmtTok(row.tokens)}</td>
                      <td class="px-2 py-1.5 text-right text-[10px]">{row.lastSeenAt ? timeAgoShort(row.lastSeenAt) : '—'}</td>
                    </tr>
                  {/each}
                </tbody>
              </table>
            {/if}
          </div>
        {/if}
      </section>

      <!-- Model access: raw or provider-grouped, with the catalog's capability
           icons, limits and a live streaming probe -->
      <section class="rounded-[14px] border border-border-subtle bg-surface p-5 shadow-[var(--shadow-card)]">
        <div class="flex flex-wrap items-center justify-between gap-4">
          <div>
            <p class="inline-flex items-center gap-2 font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-muted">
              <Icon name="psychology" size={13} /> Model access
            </p>
            <h2 class="mt-2 font-head text-[15px] font-bold text-text-main">Allowed models</h2>
          </div>
          <div class="flex items-center gap-3">
            <div class="inline-flex items-center gap-0.5 rounded-full border border-border-subtle bg-surface-2 p-0.5" role="tablist" aria-label="Allowed model layout">
              <button
                type="button"
                role="tab"
                aria-selected={modelView === 'raw'}
                onclick={() => (modelView = 'raw')}
                class="cursor-pointer rounded-full px-3 py-1 font-code text-[10px] font-bold uppercase tracking-[0.08em] transition-colors {modelView === 'raw'
                  ? 'bg-accent text-accent-fg'
                  : 'text-text-muted hover:text-text-main'}"
              >
                Raw
              </button>
              <button
                type="button"
                role="tab"
                aria-selected={modelView === 'grouped'}
                onclick={() => (modelView = 'grouped')}
                class="cursor-pointer rounded-full px-3 py-1 font-code text-[10px] font-bold uppercase tracking-[0.08em] transition-colors {modelView === 'grouped'
                  ? 'bg-accent text-accent-fg'
                  : 'text-text-muted hover:text-text-main'}"
              >
                Grouped
              </button>
            </div>
            {#if activeModels.length > 0}
              <Button variant="outline" size="sm" onclick={() => copy('all', activeModels.join(', '))}>
                {copied === 'all' ? 'Copied' : 'Copy all'}
              </Button>
            {/if}
          </div>
        </div>

        {#if activeModels.length === 0}
          <p class="mt-4 rounded-[10px] border border-border-subtle bg-surface-2 p-4 text-[12px] text-text-muted">
            Model access follows the share template policy — this link grants every model the gateway serves.
          </p>
        {:else if modelView === 'raw'}
          <div class="mt-4 grid grid-cols-1 gap-3 md:grid-cols-2 lg:grid-cols-3">
            {#each activeModels as model (model)}
              {@render modelCard(model, model)}
            {/each}
          </div>
        {:else}
          <div class="mt-4 grid grid-cols-1 gap-4 lg:grid-cols-2">
            {#each modelGroups as [provider, models] (provider)}
              <div class="min-w-0 overflow-hidden rounded-[12px] border border-border-subtle bg-surface-2">
                <div class="flex items-center justify-between gap-3 border-b border-border-subtle px-4 py-3">
                  <h3 class="min-w-0 truncate font-code text-[11px] font-bold text-text-main">{provider}</h3>
                  <span class="rounded-full bg-accent-soft px-2 py-0.5 font-code text-[10px] font-bold text-accent">{models.length}</span>
                </div>
                <div class="grid max-h-72 grid-cols-1 gap-3 overflow-y-auto p-3 custom-scrollbar">
                  {#each models as model (model)}
                    {@render modelCard(model, provider === 'Other' ? model : model.slice(provider.length + 1))}
                  {/each}
                </div>
              </div>
            {/each}
          </div>
        {/if}
      </section>

      <p class="pb-6 text-center text-[10px] text-text-subtle">
        {#if policy.kind === 'handoff'}
          Whoever shared this link can revoke it from their dashboard; revoking stops the key.
        {:else}
          Keys created here inherit this link's policy; whoever shared the link can revoke it from their dashboard.
        {/if}
      </p>
    {/if}
  </main>
</div>
