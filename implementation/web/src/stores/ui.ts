import { defineStore } from 'pinia'

export interface Toast {
  id: number
  kind: 'success' | 'error' | 'info' | 'warning'
  title: string
  message?: string
}

export interface ConfirmOptions {
  title: string
  message: string
  confirmLabel?: string
  cancelLabel?: string
  danger?: boolean
  resource?: string
  impact?: string
  requireText?: string
}

let toastSeq = 1
let confirmResolver: ((value: boolean) => void) | null = null

export const useUiStore = defineStore('ui', {
  state: () => ({
    sidebarCollapsed: localStorage.getItem('h2mp.sidebar.collapsed') === 'true',
    mobileNavOpen: false,
    commandPaletteOpen: false,
    notificationOpen: false,
    toasts: [] as Toast[],
    confirmState: null as (ConfirmOptions & { open: boolean }) | null,
  }),
  actions: {
    toggleSidebar() {
      this.sidebarCollapsed = !this.sidebarCollapsed
      localStorage.setItem('h2mp.sidebar.collapsed', String(this.sidebarCollapsed))
    },
    toast(kind: Toast['kind'], title: string, message?: string) {
      const id = toastSeq++
      this.toasts.push({ id, kind, title, message })
      setTimeout(() => this.dismissToast(id), 6000)
    },
    success(title: string, message?: string) { this.toast('success', title, message) },
    error(title: string, message?: string) { this.toast('error', title, message) },
    info(title: string, message?: string) { this.toast('info', title, message) },
    warning(title: string, message?: string) { this.toast('warning', title, message) },
    dismissToast(id: number) {
      this.toasts = this.toasts.filter((t) => t.id !== id)
    },
    confirm(options: ConfirmOptions): Promise<boolean> {
      this.closeConfirm(false)
      this.confirmState = { ...options, open: true }
      return new Promise<boolean>((resolve) => {
        confirmResolver = resolve
      })
    },
    resolveConfirm(value: boolean) {
      this.confirmState = null
      if (confirmResolver) {
        const resolve = confirmResolver
        confirmResolver = null
        resolve(value)
      }
    },
    closeConfirm(value = false) {
      if (this.confirmState) this.confirmState = null
      if (confirmResolver) {
        const resolve = confirmResolver
        confirmResolver = null
        resolve(value)
      }
    },
  },
})
