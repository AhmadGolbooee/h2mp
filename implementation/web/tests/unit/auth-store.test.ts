import { beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const apiMock = vi.hoisted(() => ({
  get: vi.fn(),
  post: vi.fn(),
}))

vi.mock('@/api/client', () => ({
  api: apiMock,
  errorMessage: (err: unknown) => (err instanceof Error ? err.message : String(err)),
}))

import { useAuthStore } from '@/stores/auth'

const me = {
  administrator: { id: 'admin-1', username: 'owner', display_name: 'Owner' },
  tenant: { id: 'tenant-1', slug: 'default', name: 'Default' },
  roles: [{ id: 'role-1', name: 'Owner' }],
  permissions: ['user:read', 'user:write', 'settings:read'],
  must_change_password: false,
}

describe('auth store', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    apiMock.get.mockReset()
    apiMock.post.mockReset()
  })

  it('checks permissions and exposes identity getters', async () => {
    apiMock.get.mockResolvedValue(me)
    const auth = useAuthStore()
    expect(auth.authenticated).toBe(false)
    await auth.fetchMe()
    expect(auth.initialized).toBe(true)
    expect(auth.authenticated).toBe(true)
    expect(auth.isOwner).toBe(true)
    expect(auth.displayName).toBe('Owner')
    expect(auth.can('user:read')).toBe(true)
    expect(auth.can(['settings:write', 'settings:read'])).toBe(true)
    expect(auth.can('backup:write')).toBe(false)
    expect(auth.can()).toBe(true)
  })

  it('handles login, TOTP challenge, verification and logout', async () => {
    apiMock.post.mockResolvedValueOnce({ totp_required: true, challenge_id: 'ch-1', expires_at: '2026-12-21T13:00:00Z' })
    const auth = useAuthStore()
    await expect(auth.login('owner', 'secret', 'default')).resolves.toBe('totp')
    expect(auth.challengeId).toBe('ch-1')
    expect(auth.authenticated).toBe(false)
    apiMock.post.mockResolvedValueOnce({ ok: true })
    apiMock.get.mockResolvedValueOnce(me)
    await expect(auth.verifyTotp('123456')).resolves.toBe(true)
    expect(auth.authenticated).toBe(true)
    apiMock.post.mockResolvedValueOnce(undefined)
    await auth.logout()
    expect(auth.authenticated).toBe(false)
  })

  it('reports login errors and failed fetch', async () => {
    apiMock.post.mockRejectedValueOnce(new Error('invalid credentials'))
    apiMock.get.mockRejectedValueOnce(new Error('unauthenticated'))
    const auth = useAuthStore()
    await expect(auth.login('owner', 'bad')).resolves.toBe('error')
    expect(auth.error).toBe('invalid credentials')
    await auth.fetchMe()
    expect(auth.me).toBeNull()
    expect(auth.initialized).toBe(true)
  })
})
