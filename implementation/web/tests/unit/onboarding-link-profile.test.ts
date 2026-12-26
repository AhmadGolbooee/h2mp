import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import OnboardingView from '@/views/OnboardingView.vue'

const localStorageStub = {
  store: new Map<string, string>(),
  getItem(key: string) { return this.store.get(key) ?? null },
  setItem(key: string, value: string) { this.store.set(key, String(value)) },
  removeItem(key: string) { this.store.delete(key) },
  clear() { this.store.clear() },
}
Object.defineProperty(window, 'localStorage', { value: localStorageStub, configurable: true, writable: true })

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { 'content-type': 'application/json' } })
}

describe('OnboardingView link profile action', () => {
  let fetchMock: ReturnType<typeof vi.fn>

  beforeEach(() => {
    localStorageStub.store.clear()
    fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    document.cookie = 'h2mp_csrf=csrf-token-123; path=/'
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    document.cookie = 'h2mp_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/'
  })

  it('offers and performs linking of the default profile to an unlinked instance', async () => {
    const patchCalls: Array<{ path: string; body: any; ifMatch: string | null }> = []
    fetchMock.mockImplementation(async (input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      const method = init?.method || 'GET'
      if (method === 'PATCH' && path.includes('/access-profiles/prof-1')) {
        patchCalls.push({
          path,
          body: JSON.parse(String(init?.body)),
          ifMatch: new Headers(init?.headers).get('If-Match'),
        })
        return jsonResponse({ id: 'prof-1', version: 3 })
      }
      if (path.includes('/instances/inst-1/diagnostics')) {
        return jsonResponse({ instance_id: 'inst-1', checks: [] })
      }
      if (path.includes('/instances')) {
        return jsonResponse({ items: [{ instance: { id: 'inst-1', name: 'edge', status: 'stopped', auth_mode: 'http' }, config: { generation: 1 } }] })
      }
      if (path.includes('/access-profiles')) {
        return jsonResponse({ items: [{ id: 'prof-1', name: 'Default', description: '', client_template: {}, subscription_formats: ['uri'], is_default: true, instance_ids: [], version: 2, created_at: '', updated_at: '' }] })
      }
      if (path.includes('/certificates') || path.includes('/users') || path.includes('/subscriptions')) {
        return jsonResponse({ items: [] })
      }
      return jsonResponse({})
    })
    setActivePinia(createPinia())
    const wrapper = mount(OnboardingView, {
      global: {
        stubs: {
          teleport: true,
          'router-link': { template: '<a><slot /></a>' },
        },
      },
      attachTo: document.body,
    })
    await flushPromises()
    const linkButton = wrapper.findAll('button').find((b) => b.text().includes('Link profile'))
    expect(linkButton, `expected link profile button; buttons=${wrapper.findAll('button').map((b) => b.text()).join('|')}`).toBeDefined()
    await linkButton!.trigger('click')
    await flushPromises()
    expect(patchCalls).toHaveLength(1)
    expect(patchCalls[0].body.instance_ids).toEqual(['inst-1'])
    expect(patchCalls[0].ifMatch).toBe('"2"')
  })
})
