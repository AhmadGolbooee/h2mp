import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { createMemoryHistory, createRouter } from 'vue-router'
import { useAuthStore } from '@/stores/auth'
import UsersView from '@/views/UsersView.vue'

// The ui store reads localStorage at init; jsdom's localStorage is not
// functional in vitest, so install a working in-memory replacement.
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

describe('UsersView create-user access profile race', () => {
  let fetchMock: ReturnType<typeof vi.fn>

  beforeEach(() => {
    fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    document.cookie = 'h2mp_csrf=csrf-token-123; path=/'
  })

  afterEach(() => {
    vi.unstubAllGlobals()
    document.cookie = 'h2mp_csrf=; expires=Thu, 01 Jan 1970 00:00:00 GMT; path=/'
  })

  async function mountView() {
    setActivePinia(createPinia())
    const auth = useAuthStore()
    // Authenticated principal with user:write so the New user button renders.
    auth.me = {
      administrator: {
        id: 'admin-1', tenant_id: 'tenant-1', username: 'owner', display_name: 'Owner',
        status: 'active', totp_enabled: false,
      },
      tenant: { id: 'tenant-1', slug: 'default', name: 'Default', status: 'active' },
      roles: [{ id: 'role-owner', name: 'Owner' }],
      permissions: ['user:write', 'user:delete', 'session:kick', 'user:read'],
      must_change_password: false,
      totp_enabled: false,
    }
    auth.initialized = true
    const router = createRouter({
      history: createMemoryHistory(),
      routes: [{ path: '/users', component: UsersView }],
    })
    await router.push('/users')
    await router.isReady()
    const wrapper = mount(UsersView, {
      global: { plugins: [router], stubs: { teleport: true } },
      attachTo: document.body,
    })
    await flushPromises()
    return wrapper
  }

  function button(wrapper: ReturnType<typeof mount>, text: string) {
    const found = wrapper.findAll('button').find((b) => b.text().includes(text))
    expect(found, `button ${text} (buttons: ${wrapper.findAll('button').map((b) => b.text()).join('|')})`).toBeDefined()
    return found!
  }

  it('falls back to the default access profile when reference data resolves after the dialog opens', async () => {
    let resolveProfiles!: (response: Response) => void
    const profilesPromise = new Promise<Response>((resolve) => { resolveProfiles = resolve })
    const postCalls: Array<{ path: string; body: any }> = []
    fetchMock.mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
      const path = String(input)
      if (init?.method === 'POST') {
        postCalls.push({ path, body: JSON.parse(String(init.body)) })
        return Promise.resolve(jsonResponse({ user: { username: 'race-user' }, secret: 'one-time-secret-value' }, 201))
      }
      if (path.includes('/access-profiles')) return profilesPromise
      return Promise.resolve(jsonResponse({ items: [] }))
    })

    const wrapper = await mountView()

    // Open the dialog BEFORE reference data resolves — the reported race.
    await button(wrapper, 'New user').trigger('click')
    const select = wrapper.find('#u-profile')
    expect(select.exists()).toBe(true)
    expect((select.element as HTMLSelectElement).value).toBe('')

    // Reference data arrives late, with a default profile.
    resolveProfiles(jsonResponse({ items: [{ id: 'prof-default', name: 'E2E Default', is_default: true }] }))
    await flushPromises()

    await wrapper.find('#u-username').setValue('race-user')
    await button(wrapper, 'Create user').trigger('click')
    await flushPromises()

    expect(postCalls).toHaveLength(1)
    expect(postCalls[0].body.access_profile_id).toBe('prof-default')
    expect(postCalls[0].body.username).toBe('race-user')
    wrapper.unmount()
  })

  it('still fails the guard when no access profile exists at all', async () => {
    fetchMock.mockImplementation((input: RequestInfo | URL, init?: RequestInit) => {
      if (init?.method === 'POST') return Promise.resolve(jsonResponse({}, 201))
      return Promise.resolve(jsonResponse({ items: [] }))
    })

    const wrapper = await mountView()
    await button(wrapper, 'New user').trigger('click')
    await wrapper.find('#u-username').setValue('race-user')
    await button(wrapper, 'Create user').trigger('click')
    await flushPromises()

    expect(wrapper.text()).toContain('Username and access profile are required')
    const postCalls = fetchMock.mock.calls.filter(([, init]) => init?.method === 'POST')
    expect(postCalls).toHaveLength(0)
    wrapper.unmount()
  })
})
