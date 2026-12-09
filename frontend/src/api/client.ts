import { ApiError } from './errors'
import { clearToken, getToken, setToken } from './token'

export interface RequestOptions {
  method?: string
  body?: unknown
  idempotencyKey?: string
  signal?: AbortSignal
}

let onUnauthorized: () => void = () => {}

// Called after a 401 that a token refresh could not fix, once the token is
// cleared. main.tsx points it at the router.
export function setUnauthorizedHandler(fn: () => void): void {
  onUnauthorized = fn
}

export function apiBase(): string {
  return (import.meta.env.VITE_API_URL ?? '') + '/api/v1'
}

function parseJSON(text: string): unknown {
  try {
    return JSON.parse(text)
  } catch {
    return undefined
  }
}

let refreshing: Promise<boolean> | null = null

// Access tokens live ~15 minutes. When one is rejected, ask for a new one
// with the httpOnly refresh cookie (the browser sends it; scripts can't read
// it). Concurrent 401s share one refresh, because each refresh replaces the
// cookie and a second parallel attempt would present the old one.
function refreshAccessToken(): Promise<boolean> {
  refreshing ??= (async () => {
    try {
      const res = await fetch(apiBase() + '/auth/refresh', { method: 'POST', credentials: 'same-origin' })
      if (!res.ok) return false
      const data = (await res.json()) as { token?: string }
      if (!data.token) return false
      setToken(data.token)
      return true
    } catch {
      return false
    } finally {
      refreshing = null
    }
  })()
  return refreshing
}

export async function request<T>(path: string, opts: RequestOptions = {}, retried = false): Promise<T> {
  const headers: Record<string, string> = {}
  const token = getToken()
  if (token) headers.Authorization = `Bearer ${token}`
  if (opts.body !== undefined) headers['Content-Type'] = 'application/json'
  if (opts.idempotencyKey) headers['Idempotency-Key'] = opts.idempotencyKey

  let res: Response
  try {
    res = await fetch(apiBase() + path, {
      method: opts.method ?? 'GET',
      headers,
      body: opts.body === undefined ? undefined : JSON.stringify(opts.body),
      signal: opts.signal,
      credentials: 'same-origin',
    })
  } catch (e) {
    if (e instanceof DOMException && e.name === 'AbortError') throw e
    throw new ApiError(0, 'network_error', 'could not reach the server')
  }

  if (res.status === 204) return undefined as T
  const text = await res.text()
  const data = text ? parseJSON(text) : undefined

  if (!res.ok) {
    // httpx.WriteError sends {"error": {code, message, fields}}.
    type Body = { code?: string; message?: string; fields?: Record<string, string> }
    const body: Body = (data as { error?: Body } | undefined)?.error ?? {}
    const err = new ApiError(
      res.status,
      body.code ?? `http_${res.status}`,
      body.message || res.statusText || `Request failed (${res.status})`,
      body.fields ?? {},
      res.headers.get('X-Request-ID') ?? undefined,
    )
    if (res.status === 401) {
      // Auth endpoints answer 401 for wrong passwords etc.; never refresh those.
      if (!retried && token && !path.startsWith('/auth/') && (await refreshAccessToken())) {
        return request<T>(path, opts, true)
      }
      clearToken()
      onUnauthorized()
    }
    throw err
  }
  return data as T
}

export function newIdempotencyKey(): string {
  if (typeof crypto.randomUUID === 'function') return crypto.randomUUID()
  const b = crypto.getRandomValues(new Uint8Array(16))
  b[6] = (b[6] & 0x0f) | 0x40
  b[8] = (b[8] & 0x3f) | 0x80
  const h = [...b].map((x) => x.toString(16).padStart(2, '0')).join('')
  return `${h.slice(0, 8)}-${h.slice(8, 12)}-${h.slice(12, 16)}-${h.slice(16, 20)}-${h.slice(20)}`
}
