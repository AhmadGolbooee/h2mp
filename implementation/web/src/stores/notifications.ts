import { defineStore } from 'pinia'
import { api } from '@/api/client'
import type { Alert } from '@/api/types'

let timer: ReturnType<typeof setTimeout> | null = null
let inFlight: AbortController | null = null

export const useNotificationsStore = defineStore('notifications', {
  state: () => ({
    unread: 0,
    alerts: [] as Alert[],
    loading: false,
    error: '',
    lastUpdated: '',
    intervalSeconds: 30,
    failureCount: 0,
    initialized: false,
  }),
  actions: {
    async refresh(silent = false) {
      if (inFlight) inFlight.abort()
      const controller = new AbortController()
      inFlight = controller
      if (!silent) this.loading = true
      try {
        const [countResp, listResp] = await Promise.all([
          api.get<{ unread: number }>('/alerts/unread-count', { signal: controller.signal }),
          api.get<{ items: Alert[] }>('/alerts', { query: { limit: 20, include_dismissed: 'false' }, signal: controller.signal }),
        ])
        this.unread = countResp.unread || 0
        this.alerts = listResp.items || []
        this.error = ''
        this.failureCount = 0
        this.lastUpdated = new Date().toISOString()
        this.initialized = true
      } catch (err) {
        if ((err as Error).name === 'AbortError') return
        this.failureCount++
        this.error = 'Unable to refresh notifications'
      } finally {
        if (inFlight === controller) inFlight = null
        if (!silent) this.loading = false
      }
    },
    startPolling() {
      this.stopPolling()
      const tick = async () => {
        await this.refresh(true)
        const backoff = Math.min(this.intervalSeconds * Math.pow(2, Math.min(this.failureCount, 4)), 300)
        const delay = this.failureCount > 0 ? backoff : this.intervalSeconds
        timer = setTimeout(tick, backoff > 0 ? delay * 1000 : 30000)
      }
      this.refresh(true).finally(() => {
        timer = setTimeout(tick, this.intervalSeconds * 1000)
      })
    },
    stopPolling() {
      if (timer) clearTimeout(timer)
      timer = null
      if (inFlight) inFlight.abort()
      inFlight = null
    },
    async markRead(id: string) {
      await api.post(`/alerts/${id}/read`)
      const alert = this.alerts.find((a) => a.id === id)
      if (alert) alert.read = true
      this.unread = Math.max(0, this.unread - 1)
    },
    async dismiss(id: string) {
      await api.post(`/alerts/${id}/dismiss`)
      this.alerts = this.alerts.filter((a) => a.id !== id)
      this.unread = Math.max(0, this.unread - 1)
    },
    async acknowledge(id: string) {
      const updated = await api.post<Alert>(`/alerts/${id}/ack`)
      const idx = this.alerts.findIndex((a) => a.id === id)
      if (idx >= 0) this.alerts[idx] = { ...this.alerts[idx], ...updated, read: true }
    },
    async resolve(id: string) {
      const updated = await api.post<Alert>(`/alerts/${id}/resolve`)
      this.alerts = this.alerts.filter((a) => a.id !== id)
      this.unread = Math.max(0, this.unread - 1)
      return updated
    },
  },
})
