<script lang="ts">
  /**
   * Model Lab — a streaming chat against a routed model.
   *
   * The request goes through the same `/v1/chat/completions` route a client
   * uses, so a model that answers here is a model that answers. Conversations
   * are kept in localStorage (bounded), because a lab is where an operator
   * compares the same prompt across providers and wants the previous turns.
   */
  import { onMount } from 'svelte'
  import { api as client, getStoredAPIKey } from '../api/client'
  import Card from '../lib/ui/Card.svelte'
  import Button from '../lib/ui/Button.svelte'
  import Icon from '../lib/ui/Icon.svelte'
  import { fmtTokens } from '../lib/compactNumber'
  import type { ActiveTab } from '../lib/router'
  import ModelPicker from './lab/ModelPicker.svelte'

  interface Props {
    onNavigate?: (tab: ActiveTab) => void
  }

  let { onNavigate = () => {} }: Props = $props()

  interface ModelRow {
    id: string
  }
  interface Message {
    role: 'user' | 'assistant'
    content: string
  }
  interface Session {
    id: string
    name: string
    model: string
    messages: Message[]
    updatedAt: number
  }

  const STORAGE_KEY = '9router-model-lab-sessions'
  const MAX_SESSIONS = 20
  const MAX_MESSAGES = 100

  let apiKey = $state('')
  let models = $state<ModelRow[]>([])
  let modelsError = $state('')
  let loadingModels = $state(false)
  let creatingKey = $state(false)
  // The catalog is hundreds of ids, so the picker is a dialog with a filter
  // rather than a <select> the operator has to scroll.
  let pickerOpen = $state(false)
  // True only when /v1 itself refused the stored key. A dashboard 401 no
  // longer clears it (see handleUnauthorized), so this is the one signal that
  // means "this key is dead, mint another".
  let keyRejected = $state(false)
  const modelIds = $derived(models.map((m) => m.id))

  let selectedModel = $state('')
  let temperature = $state('0.7')
  let maxTokens = $state('1024')
  // Thinking effort for the test turn. Empty = not sent — the model answers
  // with its default; a level maps to the reasoning_effort field the
  // OpenAI-shaped route expects, and the gateway translates for dialects that
  // name the knob differently (Anthropic budget_tokens, Gemini thinkingConfig).
  const EFFORT_LEVELS = ['', 'minimal', 'low', 'medium', 'high', 'xhigh', 'max']
  const EFFORT_LABELS: Record<string, string> = {
    '': 'Off (model default)',
    minimal: 'Minimal',
    low: 'Low',
    medium: 'Medium',
    high: 'High',
    xhigh: 'X-High',
    max: 'Max',
  }
  let effort = $state('')
  let input = $state('')

  let sessions = $state<Session[]>([])
  let currentId = $state('')
  const current = $derived(sessions.find((s) => s.id === currentId) ?? null)
  const messages = $derived(current?.messages ?? [])

  let sending = $state(false)
  let abort: AbortController | null = null
  let error = $state('')
  let lastRun = $state<{ ms: number; ttft: number; tokens: number; tps: number } | null>(null)

  function newId(): string {
    return `${Date.now().toString(36)}-${Math.random().toString(36).slice(2, 7)}`
  }

  function persist() {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify(sessions))
    } catch {
      // Private mode or quota: the session still lives in memory.
    }
  }

  function newSession(model = selectedModel): Session {
    const session: Session = {
      id: newId(),
      name: 'New chat',
      model,
      messages: [],
      updatedAt: Date.now(),
    }
    sessions = [session, ...sessions].slice(0, MAX_SESSIONS)
    currentId = session.id
    persist()
    return session
  }

  function currentOrNew(): Session {
    return current ?? newSession()
  }

  function selectSession(id: string) {
    currentId = id
    const session = sessions.find((s) => s.id === id)
    if (session?.model) selectedModel = session.model
    lastRun = null
    error = ''
  }

  function deleteSession(id: string) {
    sessions = sessions.filter((s) => s.id !== id)
    if (currentId === id) {
      currentId = sessions[0]?.id ?? ''
      if (!currentId) newSession()
    }
    persist()
  }

  function updateCurrent(patch: Partial<Session>) {
    sessions = sessions.map((s) => (s.id === currentId ? { ...s, ...patch, updatedAt: Date.now() } : s))
    persist()
  }

  onMount(() => {
    apiKey = getStoredAPIKey()
    try {
      const raw = localStorage.getItem(STORAGE_KEY)
      const parsed = raw ? (JSON.parse(raw) as Session[]) : []
      sessions = Array.isArray(parsed) ? parsed.filter((s) => s && s.id && Array.isArray(s.messages)) : []
    } catch {
      sessions = []
    }
    if (sessions.length === 0) newSession()
    else {
      currentId = sessions[0].id
      selectedModel = sessions[0].model || ''
    }
    if (apiKey) void loadModels()
  })

  async function createLabKey() {
    creatingKey = true
    error = ''
    try {
      const res = await client.createApiKey({ name: 'Model Lab' })
      if (!res.key) throw new Error('The gateway did not return the new key')
      localStorage.setItem('9router_key', res.key)
      apiKey = res.key
      keyRejected = false
      error = ''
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
      const res = await fetch('/v1/models', { headers: { Authorization: `Bearer ${apiKey}` } })
      if (!res.ok) {
        const detail = await res.text().catch(() => '')
        // A key the gateway no longer accepts is a different problem from a
        // gateway that cannot list models, and only one of them is fixed by
        // minting another key. Saying so here is what keeps the lab from
        // asking for a new key when the real fault is upstream.
        if (res.status === 401 || res.status === 403) {
          keyRejected = true
          throw new Error(detail || `The gateway rejected this key (HTTP ${res.status}).`)
        }
        throw new Error(detail || `HTTP ${res.status}`)
      }
      keyRejected = false
      const body = (await res.json()) as { data?: Array<{ id?: string }> }
      models = (body.data ?? [])
        .filter((m): m is { id: string } => typeof m.id === 'string')
        .map((m) => ({ id: m.id }))
        .sort((a, b) => a.id.localeCompare(b.id))
      // A session remembers the model it was started with. If the catalog no
      // longer publishes it — a provider dropped, a node removed — leaving it
      // selected makes every later send fail with a model-not-found the
      // operator cannot explain, so re-point at a model that exists.
      if (models.length > 0 && (!selectedModel || !models.some((m) => m.id === selectedModel))) {
        selectedModel = models[0].id
      }
    } catch (err) {
      modelsError = err instanceof Error ? err.message : String(err)
    } finally {
      loadingModels = false
    }
  }

  async function send() {
    const text = input.trim()
    if (!text || !selectedModel || sending) return
    const session = currentOrNew()
    const userMessage: Message = { role: 'user', content: text }
    const assistantMessage: Message = { role: 'assistant', content: '' }
    const history = [...session.messages, userMessage].slice(-MAX_MESSAGES)
    updateCurrent({
      model: selectedModel,
      name: session.messages.length === 0 ? text.slice(0, 40) : session.name,
      messages: [...history, assistantMessage],
    })
    input = ''
    error = ''
    sending = true
    lastRun = null
    abort = new AbortController()
    const started = performance.now()
    let firstTokenAt = 0
    let completionTokens = 0

    try {
      const body: Record<string, unknown> = {
        model: selectedModel,
        messages: history,
        stream: true,
        stream_options: { include_usage: true },
      }
      const temp = Number(temperature)
      if (Number.isFinite(temp) && temp >= 0) body.temperature = temp
      const max = Number(maxTokens)
      if (Number.isFinite(max) && max > 0) body.max_tokens = Math.round(max)
      if (EFFORT_LEVELS.includes(effort) && effort !== '') body.reasoning_effort = effort

      const res = await fetch('/v1/chat/completions', {
        method: 'POST',
        headers: { 'Content-Type': 'application/json', Authorization: `Bearer ${apiKey}` },
        body: JSON.stringify(body),
        signal: abort.signal,
      })
      if (!res.ok) throw new Error((await res.text().catch(() => '')) || `HTTP ${res.status}`)
      const reader = res.body?.getReader()
      if (!reader) throw new Error('The gateway returned no stream body.')
      const decoder = new TextDecoder()
      let buffer = ''
      let answer = ''

      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })
        const lines = buffer.split('\n')
        buffer = lines.pop() ?? ''
        for (const line of lines) {
          const trimmed = line.trim()
          if (!trimmed.startsWith('data:')) continue
          const payload = trimmed.slice(5).trim()
          if (payload === '[DONE]') continue
          let chunk: any
          try {
            chunk = JSON.parse(payload)
          } catch {
            continue
          }
          const delta = chunk?.choices?.[0]?.delta?.content
          if (typeof delta === 'string' && delta.length > 0) {
            if (firstTokenAt === 0) firstTokenAt = performance.now()
            answer += delta
            updateCurrent({
              messages: [...history, { role: 'assistant', content: answer }],
            })
          }
          if (chunk?.usage?.completion_tokens) completionTokens = chunk.usage.completion_tokens
        }
      }
      if (completionTokens === 0) completionTokens = Math.ceil(answer.length / 4)
      const elapsed = Math.round(performance.now() - started)
      lastRun = {
        ms: elapsed,
        ttft: firstTokenAt > 0 ? Math.round(firstTokenAt - started) : 0,
        tokens: completionTokens,
        tps: elapsed > 0 ? Math.round((completionTokens / (elapsed / 1000)) * 10) / 10 : 0,
      }
    } catch (err) {
      if ((err as Error)?.name === 'AbortError') {
        error = 'Stopped.'
      } else {
        error = err instanceof Error ? err.message : String(err)
      }
      // Drop the empty assistant bubble a failed turn left behind.
      const latest = sessions.find((s) => s.id === currentId)
      if (latest && latest.messages.at(-1)?.role === 'assistant' && !latest.messages.at(-1)?.content) {
        updateCurrent({ messages: latest.messages.slice(0, -1) })
      }
    } finally {
      sending = false
      abort = null
    }
  }

  function stop() {
    abort?.abort()
  }

  function copyConversation() {
    const text = messages.map((m) => `${m.role === 'user' ? 'User' : 'Assistant'}: ${m.content}`).join('\n\n')
    void navigator.clipboard?.writeText(text)
  }
</script>

<div class="flex min-w-0 flex-col gap-3 lg:flex-row">
  <Card title="Sessions" subtitle="Local to this browser" padding="md" class="lg:w-64 lg:shrink-0">
    {#snippet icon()}
      <Icon name="history" size={17} />
    {/snippet}
    <div class="flex flex-col gap-2">
      <Button variant="secondary" size="sm" onclick={() => newSession()}>
        <Icon name="add" size={14} /> New chat
      </Button>
      {#if sessions.length === 0}
        <p class="py-4 text-center text-[11px] text-text-muted">No conversations yet.</p>
      {:else}
        <div class="flex max-h-[420px] flex-col gap-1 overflow-y-auto">
          {#each sessions as session (session.id)}
            <div class="flex items-center gap-1 rounded-[7px] border {session.id === currentId
              ? 'border-border bg-surface-3'
              : 'border-transparent hover:bg-surface-2'}">
              <button
                type="button"
                onclick={() => selectSession(session.id)}
                class="min-w-0 flex-1 cursor-pointer px-2 py-1.5 text-left"
              >
                <span class="block truncate text-[11px] font-semibold text-text-main">{session.name}</span>
                <span class="block truncate font-code text-[9px] text-text-subtle">{session.model || 'no model'}</span>
              </button>
              <button
                type="button"
                onclick={() => deleteSession(session.id)}
                class="shrink-0 cursor-pointer p-1 text-text-subtle hover:text-danger"
                aria-label="Delete chat"
              >
                <Icon name="delete" size={13} />
              </button>
            </div>
          {/each}
        </div>
      {/if}
    </div>
  </Card>

  <div class="flex min-w-0 flex-1 flex-col gap-3">
    <Card title="Model Lab" subtitle="Streaming chat through /v1/chat/completions" padding="md">
      {#snippet icon()}
        <Icon name="science" size={17} />
      {/snippet}

      {#if !apiKey || keyRejected}
        <div class="flex flex-col gap-2 rounded-[10px] border border-warning/30 bg-warning/10 px-3 py-2.5 text-[12px] text-text-main">
          <p>
            {#if keyRejected}
              The gateway refused the stored key ({apiKey.slice(0, 8)}…) — it was revoked, expired, or never existed.
            {:else}
              The lab calls the gateway with one of your own API keys, and this browser has none stored.
            {/if}
          </p>
          <div class="flex flex-wrap gap-2">
            <Button variant="primary" size="sm" onclick={createLabKey} loading={creatingKey}>
              {keyRejected ? 'Replace with a new key' : 'Create a Model Lab key'}
            </Button>
            <Button variant="secondary" size="sm" onclick={() => onNavigate('endpoint')}>Open Endpoint</Button>
          </div>
          {#if error || modelsError}
            <p class="text-[11px] text-danger" role="alert">{error || modelsError}</p>
          {/if}
        </div>
      {:else}
        <div class="flex flex-wrap items-end gap-2">
          <div class="flex min-w-[220px] flex-1 flex-col gap-1">
            <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Model</span>
            <button
              type="button"
              onclick={() => (pickerOpen = true)}
              disabled={models.length === 0}
              class="flex h-8 w-full cursor-pointer items-center gap-1.5 rounded-[9px] border border-border-subtle bg-surface-2 px-2 text-left transition-colors hover:border-border focus:border-brand-500/60 focus:outline-none disabled:cursor-not-allowed disabled:opacity-70"
              aria-label="Choose a model"
            >
              <Icon name="search" size={12} class="shrink-0 text-text-subtle" />
              <span class="min-w-0 flex-1 truncate font-code text-[12px] text-text-main">
                {selectedModel || (loadingModels ? 'Loading models…' : 'No models published')}
              </span>
              <span class="shrink-0 font-code text-[10px] tabular-nums text-text-subtle">{modelIds.length}</span>
              <Icon name="expand_more" size={13} class="shrink-0 text-text-subtle" />
            </button>
          </div>
          <label class="flex w-[80px] flex-col gap-1">
            <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Temp</span>
            <input type="text" inputmode="decimal" bind:value={temperature} class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none" aria-label="Temperature" />
          </label>
          <label class="flex w-[100px] flex-col gap-1">
            <span class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Max tokens</span>
            <input type="text" inputmode="numeric" bind:value={maxTokens} class="h-8 w-full rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] tabular-nums text-text-main focus:border-brand-500/60 focus:outline-none" aria-label="Max tokens" />
          </label>
          <label class="flex w-[128px] flex-col gap-1">
            <span class="flex items-center gap-1 text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">
              Thinking
              <span title="Requests reasoning_effort on the turn. Levels the model does not support are answered by its own default — the lab shows what the provider actually does, not what we hope."
                class="cursor-help text-text-subtle">ⓘ</span>
            </span>
            <select bind:value={effort} class="h-8 w-full cursor-pointer rounded-[9px] border border-border-subtle bg-surface-2 px-2 font-code text-[12px] text-text-main focus:border-brand-500/60 focus:outline-none" aria-label="Thinking effort">
              {#each EFFORT_LEVELS as level (level)}
                <option value={level}>{EFFORT_LABELS[level]}</option>
              {/each}
            </select>
          </label>
          <Button variant="secondary" size="sm" onclick={loadModels} loading={loadingModels}>Refresh</Button>
        </div>

        {#if modelsError}<p class="mt-2 text-[11px] text-danger" role="alert">Could not list models: {modelsError}</p>{/if}

        <div class="mt-3 flex max-h-[440px] min-h-[220px] flex-col gap-2 overflow-y-auto rounded-[10px] border border-border-subtle bg-surface-2 p-2.5">
          {#if messages.length === 0}
            <p class="m-auto text-center text-[12px] text-text-muted">Ask the selected model something.</p>
          {:else}
            {#each messages as message, index (index)}
              <div class="flex {message.role === 'user' ? 'justify-end' : 'justify-start'}">
                <div class="max-w-[85%] rounded-[10px] px-3 py-2 text-[12px] leading-relaxed whitespace-pre-wrap break-words {message.role === 'user'
                  ? 'bg-accent text-accent-fg'
                  : 'border border-border-subtle bg-surface text-text-main'}">
                  {message.content || (sending && index === messages.length - 1 ? '…' : '')}
                </div>
              </div>
            {/each}
          {/if}
        </div>

        <div class="mt-2 flex flex-col gap-2">
          <textarea
            bind:value={input}
            rows="3"
            placeholder="Send a message… (⌘/Ctrl + Enter)"
            class="w-full resize-y rounded-[9px] border border-border-subtle bg-surface-2 px-2.5 py-2 text-[12px] text-text-main placeholder:text-text-subtle/70 focus:border-brand-500/60 focus:outline-none"
            onkeydown={(e) => {
              if (e.key === 'Enter' && (e.metaKey || e.ctrlKey)) void send()
            }}
          ></textarea>
          <div class="flex flex-wrap items-center gap-2">
            {#if sending}
              <Button variant="secondary" size="sm" onclick={stop}>Stop</Button>
            {:else}
              <Button variant="primary" size="sm" onclick={send} disabled={!selectedModel || !input.trim()}>Send</Button>
            {/if}
            <Button variant="ghost" size="sm" onclick={copyConversation} disabled={messages.length === 0}>Copy chat</Button>
            {#if lastRun}
              <span class="ml-auto font-code text-[11px] tabular-nums text-text-muted">
                TTFT {lastRun.ttft}ms · {lastRun.ms}ms · {fmtTokens(lastRun.tokens)} out · {lastRun.tps} tok/s
              </span>
            {/if}
          </div>
          {#if error}<p class="text-[11px] text-danger" role="alert">{error}</p>{/if}
        </div>
      {/if}
    </Card>
  </div>
</div>

<ModelPicker
  isOpen={pickerOpen}
  onClose={() => (pickerOpen = false)}
  models={modelIds}
  selected={selectedModel}
  onSelect={(id) => (selectedModel = id)}
/>
