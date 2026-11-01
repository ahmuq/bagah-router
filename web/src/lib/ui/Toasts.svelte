<script lang="ts">
  import Icon from './Icon.svelte'
  // Port of the toast stack in upstream DashboardLayout.js.
  import { notifications, type NotificationType } from '../notifications'
  import { copyToClipboard } from '../clipboard'

  function toastStyle(type: NotificationType): { wrapper: string; icon: string } {
    if (type === 'success') {
      return {
        wrapper: 'border-success/30 text-success',
        icon: 'check_circle',
      }
    }
    if (type === 'error') {
      return {
        wrapper: 'border-danger/30 text-danger',
        icon: 'error',
      }
    }
    if (type === 'warning') {
      return {
        wrapper: 'border-warning/30 text-warning',
        icon: 'warning',
      }
    }
    return {
      wrapper: 'border-info/30 text-info',
      icon: 'info',
    }
  }
</script>

<div class="fixed top-4 right-4 z-[80] flex w-[min(92vw,380px)] flex-col gap-2">
  {#each $notifications as n (n.id)}
    {@const style = toastStyle(n.type)}
    <div
      class="rounded-[10px] border bg-[var(--app-glass-strong)] px-3 py-2.5 shadow-[var(--shadow-popout)] backdrop-blur-xl {style.wrapper}"
    >
      <div class="flex items-start gap-2">
        <Icon name={style.icon} size={17} class="leading-5" />
        <div class="min-w-0 flex-1">
          {#if n.title}<p class="text-[12px] font-semibold text-text-main mb-0.5">{n.title}</p>{/if}
          <p class="text-[12px] text-text-muted whitespace-pre-wrap break-words">{n.message}</p>
        </div>
        {#if n.copyText}
          <button
            type="button"
            onclick={() => copyToClipboard(n.copyText ?? '')}
            class="shrink-0 rounded-[5px] border border-current/25 px-1.5 py-0.5 text-[10px] font-semibold cursor-pointer hover:bg-current/10"
          >
            Copy
          </button>
        {/if}
        {#if n.dismissible}
          <button
            type="button"
            onclick={() => notifications.removeNotification(n.id)}
            class="text-current/70 hover:text-current cursor-pointer"
            aria-label="Dismiss notification"
          >
            <Icon name="close" size={16} />
          </button>
        {/if}
      </div>
    </div>
  {/each}
</div>
