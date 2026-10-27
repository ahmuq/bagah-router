<script lang="ts">
  import Icon from '../lib/ui/Icon.svelte'
  /**
   * Model Lab — send one prompt through the gateway and read the answer.
   *
   * This is the fastest way to answer "is this provider actually serving?" from
   * inside the console: the request goes through the same `/v1/chat/completions`
   * route a client uses, so a model that answers here is a model that answers.
   *
   * The catalog comes from `/v1/models` with the operator's own key. Without a
   * key the lab cannot call the gateway at all, so it says so and links to the
   * page that creates one instead of failing with a 401 on Send.
   */
  import { onMount } from 'svelte'
  import { api as client, getStoredAPIKey } from '../api/client'
  import Card from '../lib/ui/Card.svelte'
  import Button from '../lib/ui/Button.svelte'
  import { fmtTokens } from '../lib/compactNumber'
  import type { ActiveTab } from '../lib/router'

  interface Props {
    onNavigate?: (tab: ActiveTab) => void
  }

  let { onNavigate = () => {} }: Props = $props()

  interface ModelRow {
    id: string
    ownedBy?: string
  }

  let apiKey = $state('')
  let models = $state<ModelRow[]>([])
  let modelsError = $state('')
  let loadingModels = $state(false)
  let creatingKey = $state(false)

  let selectedModel = $state('')
  let systemPrompt = $state('')
  let userPrompt = $state('')
  let temperature = $state('0.7')
  let maxTokens = $state('1024')

  let sending = $state(false)
  let answer = $state('')
  let error = $state('')
  let elapsedMs = $state(0)
  let usage = $state<{ prompt?: number; completion?: number } | null>(null)

  const tps = $derived.by(() => {
    if (!usage?.completion || elapsedMs <= 0) return 0
    return Math.round((usage.completion / (elapsedMs / 1000)) * 10) / 10
  })

  onMount(() => {
    apiKey = getStoredAPIKey()
    if (apiKey) void loadModels()
  })

  // Explicit, because it writes a real key to the operator's key list. The name
  // says where it came from, so a key found later in the table is not a mystery.
  async function createLabKey() {
    creatingKey = true
    error = ''
    try {
      const res = await client.createApiKey({ name: 'Model Lab' })
      if (!res.key) throw new Error('The gateway did not return the new key')
      localStorage.setItem('9router_key', res.key)
      apiKey = res.key
      await loadModels()
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      creatingKey = false
    }
  }

  async function loadModels() {
    loadingModels = true
    modelsError = ''
    try {
      const res = await fetch('/v1/models', {
        headers: { Authorization: `Bearer ${apiKey}` },
      })
      if (!res.ok) {
        const detail = await res.text().catch(() => '')
        throw new Error(detail || `HTTP ${res.status}`)
      }
      const body = (await res.json()) as { data?: Array<{ id?: string; owned_by?: string }> }
      models = (body.data ?? [])
        .filter((m): m is { id: string; owned_by?: string } => typeof m.id === 'string')
        .map((m) => ({ id: m.id, ownedBy: m.owned_by }))
        .sort((a, b) => a.id.localeCompare(b.id))
      if (!selectedModel && models.length > 0) selectedModel = models[0].id
    } catch (err) {
      modelsError = err instanceof Error ? err.message : String(err)
    } finally {
      loadingModels = false
    }
  }

  async function send() {
    if (!selectedModel || !userPrompt.trim() || sending) return
    sending = true
    error = ''
    answer = ''
    usage = null
    elapsedMs = 0
    const started = performance.now()
    try {
      const messages: Array<{ role: string; content: string }> = []
      if (systemPrompt.trim()) messages.push({ role: 'system', content: systemPrompt.trim() })
      messages.push({ role: 'user', content: userPrompt })
      const body: Record<string, unknown> = {
        model: selectedModel,
        messages,
        stream: false,
      }
      const temp = Number(temperature)
      if (Number.isFinite(temp) && temp >= 0) body.temperature = temp
      const max = Number(maxTokens)
      if (Number.isFinite(max) && max > 0) body.max_tokens = Math.round(max)

      const res = await fetch('/v1/chat/completions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${apiKey}` },
        body: JSON.stringify(body),
      })
      elapsedMs = Math.round(performance.now() - started)
      const text = await res.text()
      if (!res.ok) {
        throw new Error(text || `HTTP ${res.status}`)
      }
      let parsed: any = null
      try {
        parsed = JSON.parse(text)
      } catch {
        throw new Error(`The gateway answered with non-JSON: ${text.slice(0, 200)}`)
      }
      const choice = parsed?.choices?.[0]?.message?.content
      answer = typeof choice === 'string' ? choice : JSON.stringify(parsed, null, 2)
      if (parsed?.usage) {
        usage = {
          prompt: parsed.usage.prompt_tokens,
          completion: parsed.usage.completion_tokens,
        }
      }
    } catch (err) {
      error = err instanceof Error ? err.message : String(err)
    } finally {
      sending = false
    }
  }

  function copyAnswer() {
    if (answer) void navigator.clipboard?.writeText(answer)
  }
</script>

<div class="flex min-w-0 flex-col gap-3">
  <Card title="Model Lab" subtitle="One prompt through /v1/chat/completions, against a routed model" padding="md">
    {#snippet icon()}
      <Icon name="science" size={17} />
    {/snippet}

    {#if !apiKey}
      <div class="flex flex-col gap-2 rounded-[10px] border border-warning/30 bg-warning/10 px-3 py-2.5 text-[12px] text-text-main">
        <p>
          The lab calls the gateway with one of your own API keys, and this browser has
          none stored. Create a key on the Endpoint page, then run a request through it there once.
        </p>
        <div class="flex flex-wrap gap-2">
          <Button variant="primary" size="sm" onclick={createLabKey} loading={creatingKey}>
            Create a Model Lab key
          </Button>
          <Button variant="secondary" size="sm" onclick={() => onNavigate('endpoint')}>Open Endpoint</Button>
        </div>
        {#if error}
          <p class="text-[11px] text-danger" role="alert">{error}</p>
        {/if}
      </div>
    {:else}
      <div class="flex flex-wrap items-end gap-2">
        <label class="flex min-w-[220px] flex-1 flex-col gap-1">
          <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Model</span>
          <select
            bind:value={selectedModel}
            class="h-8 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none"
            aria-label="Model"
          >
            {#if models.length === 0}
              <option value="">{loadingModels ? 'Loading models…' : 'No models published'}</option>
            {/if}
            {#each models as model (model.id)}
              <option value={model.id}>{model.id}</option>
            {/each}
          </select>
        </label>
        <label class="flex w-[92px] flex-col gap-1">
          <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Temp</span>
          <input
            type="text"
            inputmode="decimal"
            bind:value={temperature}
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
            aria-label="Temperature"
          />
        </label>
        <label class="flex w-[110px] flex-col gap-1">
          <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Max tokens</span>
          <input
            type="text"
            inputmode="numeric"
            bind:value={maxTokens}
            class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none"
            aria-label="Max tokens"
          />
        </label>
        <Button variant="secondary" size="sm" onclick={loadModels} loading={loadingModels}>Refresh models</Button>
      </div>

      {#if modelsError}
        <p class="mt-2 text-[11px] text-danger" role="alert">Could not list models: {modelsError}</p>
      {/if}

      <div class="mt-3 grid gap-2 lg:grid-cols-2">
        <label class="flex flex-col gap-1">
          <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">System prompt (optional)</span>
          <textarea
            bind:value={systemPrompt}
            rows="3"
            placeholder="You are a concise assistant."
            class="w-full resize-y rounded-[9px] border border-border-subtle bg-surface-2 px-2.5 py-2 text-[12px] text-text-main placeholder:text-text-subtle/70 focus:border-brand-500/60 focus:outline-none"
          ></textarea>
        </label>
        <label class="flex flex-col gap-1">
          <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Prompt</span>
          <textarea
            bind:value={userPrompt}
            rows="3"
            placeholder="Say hello in one sentence."
            class="w-full resize-y rounded-[9px] border border-border-subtle bg-surface-2 px-2.5 py-2 text-[12px] text-text-main placeholder:text-text-subtle/70 focus:border-brand-500/60 focus:outline-none"
            onkeydown={(e) => {
              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) void send()
            }}
          ></textarea>
        </label>
      </div>

      <div class="mt-2 flex flex-wrap items-center gap-2">
        <Button variant="primary" size="sm" onclick={send} loading={sending} disabled={!selectedModel || !userPrompt.trim()}>
          Send prompt
        </Button>
        <span class="text-[11px] text-text-muted">⌘/Ctrl + Enter sends. One request, no streaming.</span>
        {#if elapsedMs > 0}
          <span class="ml-auto font-code text-[11px] tabular-nums text-text-muted">
            {elapsedMs}ms
            {#if usage?.completion}{fmtTokens(usage.completion)} out · {tps} tok/s{/if}
          </span>
        {/if}
      </div>

      {#if error}
        <div class="mt-3 rounded-[10px] border border-danger/30 bg-danger/10 px-3 py-2 text-[12px] text-danger" role="alert">
          <p class="break-words">{error}</p>
        </div>
      {/if}

      {#if answer}
        <div class="mt-3 rounded-[10px] border border-border-subtle bg-surface-2">
          <div class="flex items-center justify-between gap-2 border-b border-border-subtle px-3 py-2">
            <span class="font-code text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Response</span>
            <button
              type="button"
              onclick={copyAnswer}
              class="cursor-pointer rounded-[5px] px-1.5 py-0.5 text-[10px] font-semibold text-text-muted transition-colors hover:bg-surface-3 hover:text-text-main"
            >
              Copy
            </button>
          </div>
          <pre class="max-h-[420px] overflow-auto whitespace-pre-wrap break-words px-3 py-2.5 font-body text-[12px] leading-relaxed text-text-main">{answer}</pre>
        </div>
      {/if}
    {/if}
  </Card>
</div>
