import { defineStore } from 'pinia'
import { api, errorMessage } from '@/api/client'
import type { MeResponse } from '@/api/types'

interface LoginResponse {
  totp_required?: boolean
  challenge_id?: string
  expires_at?: string
  must_change_password?: boolean
}

export const useAuthStore = defineStore('auth', {
  state: () => ({
    me: null as MeResponse | null,
    initialized: false,
    loading: false,
    error: '',
    challengeId: '',
    challengeExpiresAt: '',
  }),
  getters: {
    authenticated: (state) => !!state.me,
    permissions: (state) => state.me?.permissions || [],
    isOwner: (state) => (state.me?.roles || []).some((r) => r.name === 'Owner'),
    displayName: (state) => state.me?.administrator.display_name || state.me?.administrator.username || '',
  },
  actions: {
    can(permission?: string | string[]): boolean {
      if (!permission) return true
      const required = Array.isArray(permission) ? permission : [permission]
      return required.some((p) => this.permissions.includes(p))
    },
    async fetchMe() {
      try {
        this.me = await api.get<MeResponse>('/auth/me')
      } catch {
        this.me = null
      } finally {
        this.initialized = true
      }
      return this.me
    },
    async login(username: string, password: string, tenantSlug?: string): Promise<'ok' | 'totp' | 'error'> {
      this.loading = true
      this.error = ''
      this.challengeId = ''
      try {
        const result = await api.post<LoginResponse>('/auth/login', {
          username, password, tenant_slug: tenantSlug || 'default',
        })
        if (result?.totp_required) {
          this.challengeId = result.challenge_id || ''
          this.challengeExpiresAt = result.expires_at || ''
          return 'totp'
        }
        await this.fetchMe()
        return 'ok'
      } catch (err) {
        this.error = errorMessage(err)
        return 'error'
      } finally {
        this.loading = false
      }
    },
    async verifyTotp(code: string): Promise<boolean> {
      this.loading = true
      this.error = ''
      try {
        await api.post('/auth/totp/verify', { challenge_id: this.challengeId, code })
        this.challengeId = ''
        await this.fetchMe()
        return true
      } catch (err) {
        this.error = errorMessage(err)
        return false
      } finally {
        this.loading = false
      }
    },
    async changePassword(currentPassword: string, newPassword: string): Promise<boolean> {
      this.loading = true
      this.error = ''
      try {
        await api.post('/auth/password/change', { current_password: currentPassword, new_password: newPassword })
        await this.fetchMe()
        return true
      } catch (err) {
        this.error = errorMessage(err)
        return false
      } finally {
        this.loading = false
      }
    },
    async logout() {
      try {
        await api.post('/auth/logout')
      } catch {
        // session may already be gone
      }
      this.me = null
    },
  },
})
