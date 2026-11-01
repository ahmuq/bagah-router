// Port of upstream src/store/notificationStore.js (zustand) to a Svelte store.
// Global toast notification system used across dashboard pages.
import { writable } from 'svelte/store'

export type NotificationType = 'success' | 'error' | 'warning' | 'info'

export interface Notification {
  id: number
  type: NotificationType
  message: string
  title?: string | null
  duration: number
  dismissible: boolean
  /** When set, the toast offers a Copy action for exactly this text. */
  copyText?: string
}

let idCounter = 0

function createNotificationStore() {
  const { subscribe, update } = writable<Notification[]>([])

  function removeNotification(id: number) {
    update((list) => list.filter((n) => n.id !== id))
  }

  function addNotification(opts: {
    type?: NotificationType
    message: string
    title?: string | null
    duration?: number
    dismissible?: boolean
    copyText?: string
  }): number {
    const id = ++idCounter
    const entry: Notification = {
      id,
      type: opts.type || 'info',
      message: opts.message,
      title: opts.title || null,
      duration: opts.duration ?? 5000,
      dismissible: opts.dismissible ?? true,
      ...(opts.copyText ? { copyText: opts.copyText } : {}),
    }
    update((list) => [...list, entry])
    if (entry.duration > 0) {
      setTimeout(() => removeNotification(id), entry.duration)
    }
    return id
  }

  return {
    subscribe,
    addNotification,
    removeNotification,
    clearAll: () => update(() => []),
    success: (message: string, title?: string | null, copyText?: string) =>
      addNotification({ type: 'success', message, title, copyText }),
    error: (message: string, title?: string | null, copyText?: string) =>
      addNotification({ type: 'error', message, title, duration: 8000, copyText }),
    warning: (message: string, title?: string | null, copyText?: string) =>
      addNotification({ type: 'warning', message, title, copyText }),
    info: (message: string, title?: string | null, copyText?: string) =>
      addNotification({ type: 'info', message, title, copyText }),
  }
}

export const notifications = createNotificationStore()
