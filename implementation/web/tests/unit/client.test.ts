import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, errorMessage } from '@/api/client'

function jsonResponse(body: unknown, status = 200, headers: Record<string, string> = {}) {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'content-type': 'application/json', ...headers },
  })
}

describe('api client', () => {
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

  it('prefixes /api/v1, adds query params skipping empty values, sends credentials', async () => {
    fetchMock.mockResolvedValue(jsonResponse({ items: [] }))
    await api.get('/users', { query: { status: 'active', limit: 25, cursor: '', sort: undefined } })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toBe('/api/v1/users?status=active&limit=25')
    expect(init.credentials).toBe('same-origin')
    expect(init.headers['X-CSRF-Token']).toBeUndefined()
  })

  it('does not double prefix absolute API paths', async () => {
    fetchMock.mockResolvedValue(jsonResponse({ ok: true }))
    await api.get('/api/v1/openapi.json')
    expect(fetchMock.mock.calls[0][0]).toBe('/api/v1/openapi.json')
  })

  it('adds CSRF header from cookie for non-GET methods', async () => {
    fetchMock.mockResolvedValue(jsonResponse({ id: 'x' }, 201))
    await api.post('/users', { username: 'alice' })
    const [, init] = fetchMock.mock.calls[0]
    expect(init.method).toBe('POST')
    expect(init.headers['X-CSRF-Token']).toBe('csrf-token-123')
    expect(init.headers['Content-Type']).toBe('application/json')
    expect(init.body).toBe(JSON.stringify({ username: 'alice' }))
  })

  it('handles 204 responses without parsing body', async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }))
    await expect(api.delete('/users/1')).resolves.toBeUndefined()
  })

  it('parses RFC7807 problem errors into ApiError and formats message', async () => {
    fetchMock.mockResolvedValue(jsonResponse({
      title: 'Validation failed', status: 422, code: 'validation_failed', detail: 'invalid input',
      errors: [{ path: 'username', code: 'required', message: 'is required' }],
    }, 422))
    const error = (await api.post('/users', {}).catch((e) => e)) as ApiError
    expect(error).toBeInstanceOf(ApiError)
    expect(error.status).toBe(422)
    expect(error.code).toBe('validation_failed')
    expect(errorMessage(error)).toBe('invalid input: username is required')
  })

  it('maps network failures and unauthenticated errors', async () => {
    fetchMock.mockRejectedValue(new TypeError('failed'))
    const error = (await api.get('/auth/me').catch((e) => e)) as ApiError
    expect(error).toBeInstanceOf(ApiError)
    expect(error.code).toBe('network_error')
    expect(errorMessage(new ApiError(401, 'unauthenticated', 'auth required', null))).toBe('Your session expired. Please sign in again.')
    expect(errorMessage(new Error('boom'))).toBe('boom')
    expect(errorMessage('nope')).toBe('Unexpected error')
  })

  it('returns text and blob responses and surfaces errors', async () => {
    fetchMock.mockResolvedValueOnce(new Response('csv,data', { status: 200, headers: { 'content-type': 'text/csv' } }))
    await expect(api.text('/users/export')).resolves.toBe('csv,data')
    fetchMock.mockResolvedValueOnce(new Response('abc', { status: 200, headers: { 'content-type': 'application/octet-stream' } }))
    const blob = await api.blob('/backups/1/download')
    expect(blob.blob).toBeInstanceOf(Blob)
    fetchMock.mockResolvedValueOnce(new Response('<xml>', { status: 200, headers: { 'content-type': 'application/xml' } }))
    await expect(api.get('/render')).resolves.toBe('<xml>')
    fetchMock.mockResolvedValueOnce(jsonResponse({ code: 'forbidden', detail: 'no' }, 403))
    await expect(api.text('/system/logs')).rejects.toMatchObject({ status: 403, code: 'forbidden' })
  })
})
