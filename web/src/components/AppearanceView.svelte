<script lang="ts">
  /**
   * Appearance — the backdrop behind the glass shell, on its own page.
   *
   * The image is a server setting (uploaded to DATA_DIR/uploads and published
   * through /api/settings), so one upload reaches every device that opens the
   * dashboard. The framing knobs stay client-side: they are a per-device
   * preference and are not part of the settings this page saves.
   */
  import { Palette, Upload } from 'lucide-svelte'
  import Card from '../lib/ui/Card.svelte'
  import Toggle from '../lib/ui/Toggle.svelte'
  import { api } from '../api/client'
  import {
    applyServedBackground,
    backgroundSettings,
    clearBackgroundImage,
    setBackgroundImage,
    updateBackground,
  } from '../lib/background.svelte'

  let bg = $derived(backgroundSettings())
  let bgError = $state('')
  let bgBusy = $state(false)

  async function handleBackgroundPick(event: Event) {
    const input = event.currentTarget as HTMLInputElement
    const file = input.files?.[0]
    input.value = ''
    if (!file) return
    bgBusy = true
    bgError = ''
    try {
      // Server first: the artwork is one setting for the gateway, so a failed
      // upload must not leave this browser showing an image nobody else has.
      const saved = await api.uploadBackground(file)
      applyServedBackground({
        url: saved.url,
        kind: saved.mediaType.startsWith('video/') ? 'video' : 'image',
        revision: saved.revision,
      })
      // Keep an identical local copy so the picker still has a preview when the
      // settings read has not come back yet.
      await setBackgroundImage(file).catch(() => {})
    } catch (err) {
      bgError = err instanceof Error ? err.message : String(err)
    } finally {
      bgBusy = false
    }
  }

  async function handleBackgroundClear() {
    bgError = ''
    try {
      await api.clearBackground()
      applyServedBackground(null)
      await clearBackgroundImage()
    } catch (err) {
      bgError = err instanceof Error ? err.message : String(err)
    }
  }
</script>

<div class="space-y-4">
    <!-- Appearance: the backdrop behind the glass shell. Client-side only —
         the image is a blob in IndexedDB and the framing is localStorage, so a
         change applies immediately and is not part of the server settings this
         page saves. -->
    <Card padding="md" class="space-y-4">
      <div class="flex items-center justify-between pb-2 border-b border-border">
        <div class="flex items-center gap-2">
          <Palette class="w-4 h-4 text-brand-500" />
          <h2 class="text-sm font-bold text-text-main">Appearance</h2>
        </div>
        <Toggle
          checked={bg.enabled}
          size="sm"
          label="Show background"
          onChange={(val: boolean) => updateBackground({ enabled: val })}
        />
      </div>

      <div class="flex flex-col gap-4 sm:flex-row">
        <div class="h-28 w-full shrink-0 overflow-hidden rounded-[10px] border border-border-subtle bg-surface-2 sm:w-56">
          <div
            class="h-full w-full bg-cover bg-center"
            style="background-image: var(--app-bg-image, url('/app-backdrop.svg'))"
            aria-hidden="true"
          ></div>
        </div>

        <div class="min-w-0 flex-1 space-y-3 text-xs">
          <p class="text-text-muted leading-relaxed">
            The artwork behind the sidebar and panels. The bundled backdrop is drawn in
            gradients; upload a wallpaper or a muted video to use your own. It never
            leaves this browser, and the file is capped at 12 MB so the box keeps its memory.
          </p>

          <div class="flex flex-wrap items-center gap-2">
            <label
              class="inline-flex cursor-pointer items-center gap-1.5 rounded-[9px] border border-border-subtle bg-surface-2 px-3 py-1.5 text-xs font-semibold text-text-main transition-colors hover:bg-surface-3 {bgBusy
                ? 'pointer-events-none opacity-60'
                : ''}"
            >
              <Upload class="w-3.5 h-3.5" />
              {bgBusy ? 'Uploading…' : bg.hasCustom ? 'Replace image' : 'Upload image'}
              <input type="file" accept="image/*,video/*" class="hidden" onchange={handleBackgroundPick} />
            </label>
            {#if bg.hasCustom}
              <button
                type="button"
                onclick={handleBackgroundClear}
                class="inline-flex cursor-pointer items-center gap-1.5 rounded-[9px] border border-border-subtle px-3 py-1.5 text-xs font-medium text-text-muted transition-colors hover:bg-surface-2 hover:text-text-main"
              >
                Use default
              </button>
            {/if}
          </div>

          {#if bgError}
            <p class="text-[11px] text-danger">{bgError}</p>
          {/if}

          <div class="grid gap-3 sm:grid-cols-3">
            <label class="flex flex-col gap-1">
              <span class="flex items-center justify-between text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle">
                Opacity <span class="font-code normal-case tracking-normal text-text-muted">{bg.opacity}%</span>
              </span>
              <input
                type="range"
                min="0"
                max="100"
                step="1"
                value={bg.opacity}
                oninput={(e) => updateBackground({ opacity: Number((e.currentTarget as HTMLInputElement).value) })}
                class="w-full accent-brand-500"
                aria-label="Background opacity"
              />
            </label>
            <label class="flex flex-col gap-1">
              <span class="flex items-center justify-between text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle">
                Blur <span class="font-code normal-case tracking-normal text-text-muted">{bg.blur}px</span>
              </span>
              <input
                type="range"
                min="0"
                max="40"
                step="1"
                value={bg.blur}
                oninput={(e) => updateBackground({ blur: Number((e.currentTarget as HTMLInputElement).value) })}
                class="w-full accent-brand-500"
                aria-label="Background blur"
              />
            </label>
            <label class="flex flex-col gap-1">
              <span class="flex items-center justify-between text-[10px] font-semibold uppercase tracking-[0.08em] text-text-subtle">
                Zoom <span class="font-code normal-case tracking-normal text-text-muted">{bg.scale}%</span>
              </span>
              <input
                type="range"
                min="100"
                max="180"
                step="1"
                value={bg.scale}
                oninput={(e) => updateBackground({ scale: Number((e.currentTarget as HTMLInputElement).value) })}
                class="w-full accent-brand-500"
                aria-label="Background zoom"
              />
            </label>
          </div>

          <div class="grid gap-3 border-t border-border-subtle pt-3 sm:grid-cols-2">
            <div class="space-y-2">
              <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Panels</p>
              <label class="flex flex-col gap-1">
                <span class="flex items-center justify-between text-[10px] text-text-muted">
                  Opacity <span class="font-code text-text-muted">{bg.cardsAlpha}%</span>
                </span>
                <input
                  type="range" min="0" max="100" step="1" value={bg.cardsAlpha}
                  oninput={(e) => updateBackground({ cardsAlpha: Number((e.currentTarget as HTMLInputElement).value) })}
                  class="w-full accent-brand-500" aria-label="Panel opacity"
                />
              </label>
              <label class="flex flex-col gap-1">
                <span class="flex items-center justify-between text-[10px] text-text-muted">
                  Blur <span class="font-code text-text-muted">{bg.cardsBlur}px</span>
                </span>
                <input
                  type="range" min="0" max="40" step="1" value={bg.cardsBlur}
                  oninput={(e) => updateBackground({ cardsBlur: Number((e.currentTarget as HTMLInputElement).value) })}
                  class="w-full accent-brand-500" aria-label="Panel blur"
                />
              </label>
            </div>
            <div class="space-y-2">
              <p class="text-[10px] font-bold uppercase tracking-[0.08em] text-text-subtle">Sidebar &amp; topbar</p>
              <label class="flex flex-col gap-1">
                <span class="flex items-center justify-between text-[10px] text-text-muted">
                  Opacity <span class="font-code text-text-muted">{bg.chromeAlpha}%</span>
                </span>
                <input
                  type="range" min="0" max="100" step="1" value={bg.chromeAlpha}
                  oninput={(e) => updateBackground({ chromeAlpha: Number((e.currentTarget as HTMLInputElement).value) })}
                  class="w-full accent-brand-500" aria-label="Sidebar and topbar opacity"
                />
              </label>
              <label class="flex flex-col gap-1">
                <span class="flex items-center justify-between text-[10px] text-text-muted">
                  Blur <span class="font-code text-text-muted">{bg.chromeBlur}px</span>
                </span>
                <input
                  type="range" min="0" max="40" step="1" value={bg.chromeBlur}
                  oninput={(e) => updateBackground({ chromeBlur: Number((e.currentTarget as HTMLInputElement).value) })}
                  class="w-full accent-brand-500" aria-label="Sidebar and topbar blur"
                />
              </label>
            </div>
          </div>
        </div>
      </div>
    </Card>

</div>
