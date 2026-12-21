export interface ApiProblem {
  type?: string
  title?: string
  status?: number
  code?: string
  detail?: string
  instance?: string
  request_id?: string
  errors?: Array<{ path?: string; code?: string; message?: string }>
}

export class ApiError extends Error {
  status: number
  code: string
  problem: ApiProblem | null

  constructor(status: number, code: string, message: string, problem: ApiProblem | null) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.problem = problem
  }
}

function readCookie(name: string): string {
  if (typeof document === 'undefined') return ''
  const prefix = `${name}=`
  for (const part of document.cookie.split(';')) {
    const item = part.trim()
    if (item.startsWith(prefix)) return decodeURIComponent(item.slice(prefix.length))
  }
  return ''
}

export interface RequestOptions {
  query?: Record<string, string | number | boolean | undefined | null>
  body?: unknown
  signal?: AbortSignal
  headers?: Record<string, string>
  raw?: boolean
}

function buildUrl(path: string, query?: RequestOptions['query']): string {
  const base = path.startsWith('/api/') || path.startsWith('/sub/') ? path : `/api/v1${path}`
  if (!query) return base
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(query)) {
    if (value !== undefined && value !== null && value !== '') params.set(key, String(value))
  }
  const qs = params.toString()
  return qs ? `${base}?${qs}` : base
}

async function parseProblem(resp: Response): Promise<ApiError> {
  let problem: ApiProblem | null = null
  let text = ''
  try {
    text = await resp.text()
    if (text) problem = JSON.parse(text) as ApiProblem
  } catch {
    problem = null
  }
  const code = problem?.code || `http_${resp.status}`
  const message = problem?.detail || problem?.title || text || `Request failed (HTTP ${resp.status})`
  return new ApiError(resp.status, code, message, problem)
}

async function request<T>(method: string, path: string, options: RequestOptions = {}): Promise<T> {
  const headers: Record<string, string> = { Accept: 'application/json', ...(options.headers || {}) }
  const init: RequestInit = { method, headers, credentials: 'same-origin', signal: options.signal }
  if (options.body !== undefined) {
    headers['Content-Type'] = 'application/json'
    init.body = JSON.stringify(options.body)
  }
  if (method !== 'GET' && method !== 'HEAD') {
    const csrf = readCookie('h2mp_csrf')
    if (csrf) headers['X-CSRF-Token'] = csrf
  }
  let resp: Response
  try {
    resp = await fetch(buildUrl(path, options.query), init)
  } catch (err) {
    if ((err as Error).name === 'AbortError') throw err
    throw new ApiError(0, 'network_error', 'Unable to reach the control plane', null)
  }
  if (!resp.ok) throw await parseProblem(resp)
  if (options.raw) return (await resp.arrayBuffer()) as T
  if (resp.status === 204) return undefined as T
  const contentType = resp.headers.get('content-type') || ''
  if (contentType.includes('application/json')) return (await resp.json()) as T
  return (await resp.text()) as T
}

export const api = {
  send: <T>(method: string, path: string, options?: RequestOptions) => request<T>(method, path, options),
  get: <T>(path: string, options?: RequestOptions) => request<T>('GET', path, options),
  post: <T>(path: string, body?: unknown, options?: RequestOptions) => request<T>('POST', path, { ...options, body }),
  put: <T>(path: string, body?: unknown, options?: RequestOptions) => request<T>('PUT', path, { ...options, body }),
  patch: <T>(path: string, body?: unknown, options?: RequestOptions) => request<T>('PATCH', path, { ...options, body }),
  delete: <T>(path: string, options?: RequestOptions) => request<T>('DELETE', path, options),
  async text(path: string, options?: RequestOptions): Promise<string> {
    const base = path.startsWith('/api/') ? path : `/api/v1${path}`
    const resp = await fetch(buildUrl(base, options?.query), {
      credentials: 'same-origin', signal: options?.signal, headers: options?.headers,
    })
    if (!resp.ok) throw await parseProblem(resp)
    return resp.text()
  },
  async blob(path: string, options?: RequestOptions): Promise<{ blob: Blob; contentType: string; filename?: string }> {
    const base = path.startsWith('/api/') ? path : `/api/v1${path}`
    const resp = await fetch(buildUrl(base, options?.query), {
      credentials: 'same-origin', signal: options?.signal, headers: options?.headers,
    })
    if (!resp.ok) throw await parseProblem(resp)
    return { blob: await resp.blob(), contentType: resp.headers.get('content-type') || '', filename: resp.headers.get('content-disposition') || undefined }
  },
  openapiUrl: '/api/v1/openapi.json',
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiError) {
    if (err.code === 'unauthenticated') return 'Your session expired. Please sign in again.'
    if (err.problem?.errors?.length) {
      return `${err.message}: ${err.problem.errors.map((e) => e.path ? `${e.path} ${e.message}` : e.message).join('; ')}`
    }
    return err.message
  }
  if (err instanceof Error) return err.message
  return 'Unexpected error'
}
