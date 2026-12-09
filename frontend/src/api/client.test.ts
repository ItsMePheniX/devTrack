import { beforeEach, describe, expect, it, vi } from 'vitest'
import { newIdempotencyKey, request, setUnauthorizedHandler } from './client'
import { ApiError } from './errors'
import { getToken, setToken } from './token'

const fetchMock = vi.fn()

function jsonResponse(status: number, body?: unknown, headers: Record<string, string> = {}): Response {
  return new Response(body === undefined ? null : JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json', ...headers },
  })
}

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
  setUnauthorizedHandler(() => {})
})

describe('request', () => {
  it('sends the bearer token and a JSON body', async () => {
    setToken('tok')
    fetchMock.mockResolvedValue(jsonResponse(200, { ok: true }))

    const out = await request<{ ok: boolean }>('/things', { method: 'POST', body: { a: 1 } })

    expect(out).toEqual({ ok: true })
    const [url, init] = fetchMock.mock.calls[0]
    expect(url).toMatch(/\/api\/v1\/things$/)
    expect(init.method).toBe('POST')
    expect(init.headers.Authorization).toBe('Bearer tok')
    expect(init.headers['Content-Type']).toBe('application/json')
    expect(init.body).toBe('{"a":1}')
  })

  it('omits Authorization and Content-Type when there is no token or body', async () => {
    fetchMock.mockResolvedValue(jsonResponse(200, []))
    await request('/things')
    const [, init] = fetchMock.mock.calls[0]
    expect(init.method).toBe('GET')
    expect(init.headers.Authorization).toBeUndefined()
    expect(init.headers['Content-Type']).toBeUndefined()
    expect(init.body).toBeUndefined()
  })

  it('sends Idempotency-Key when given', async () => {
    fetchMock.mockResolvedValue(jsonResponse(201, {}))
    await request('/things', { method: 'POST', body: {}, idempotencyKey: 'k-1' })
    expect(fetchMock.mock.calls[0][1].headers['Idempotency-Key']).toBe('k-1')
  })

  it('returns undefined for 204', async () => {
    fetchMock.mockResolvedValue(new Response(null, { status: 204 }))
    await expect(request('/things', { method: 'DELETE' })).resolves.toBeUndefined()
  })

  it('parses API errors into ApiError', async () => {
    fetchMock.mockResolvedValue(
      jsonResponse(
        422,
        { error: { code: 'validation_failed', message: 'request has invalid fields', fields: { title: 'is required' } } },
        { 'X-Request-ID': 'req-1' },
      ),
    )
    const err = await request('/things').catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    const apiErr = err as ApiError
    expect(apiErr.status).toBe(422)
    expect(apiErr.code).toBe('validation_failed')
    expect(apiErr.fields).toEqual({ title: 'is required' })
    expect(apiErr.requestId).toBe('req-1')
  })

  it('clears the token and calls the handler when the refresh also fails', async () => {
    setToken('old')
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    fetchMock.mockImplementation(async () => jsonResponse(401, { error: { code: 'unauthorized', message: 'token expired' } }))
    await expect(request('/me')).rejects.toBeInstanceOf(ApiError)
    expect(getToken()).toBeNull()
    expect(handler).toHaveBeenCalledOnce()
    const urls = fetchMock.mock.calls.map((c) => String(c[0]))
    expect(urls).toHaveLength(2)
    expect(urls[1]).toMatch(/\/api\/v1\/auth\/refresh$/)
  })

  it('refreshes an expired token once and retries the request', async () => {
    setToken('expired')
    const handler = vi.fn()
    setUnauthorizedHandler(handler)
    fetchMock.mockImplementation(async (url: string, init: RequestInit) => {
      if (url.endsWith('/auth/refresh')) return jsonResponse(200, { token: 'fresh' })
      const auth = (init.headers as Record<string, string>).Authorization
      return auth === 'Bearer fresh' ? jsonResponse(200, { ok: true }) : jsonResponse(401, { error: { code: 'unauthorized' } })
    })
    await expect(request('/me')).resolves.toEqual({ ok: true })
    expect(getToken()).toBe('fresh')
    expect(handler).not.toHaveBeenCalled()
  })

  it('shares one refresh between parallel requests', async () => {
    setToken('expired')
    let refreshes = 0
    fetchMock.mockImplementation(async (url: string, init: RequestInit) => {
      if (url.endsWith('/auth/refresh')) {
        refreshes++
        return jsonResponse(200, { token: 'fresh' })
      }
      const auth = (init.headers as Record<string, string>).Authorization
      return auth === 'Bearer fresh' ? jsonResponse(200, {}) : jsonResponse(401, {})
    })
    await Promise.all([request('/a'), request('/b'), request('/c')])
    expect(refreshes).toBe(1)
  })

  it('does not refresh when an auth endpoint answers 401', async () => {
    fetchMock.mockImplementation(async () => jsonResponse(401, { error: { code: 'unauthorized', message: 'invalid email or password' } }))
    setToken('tok')
    await expect(request('/auth/login', { method: 'POST', body: {} })).rejects.toBeInstanceOf(ApiError)
    expect(fetchMock).toHaveBeenCalledOnce()
  })

  it('turns network failures into status 0', async () => {
    fetchMock.mockRejectedValue(new TypeError('Failed to fetch'))
    const err = (await request('/things').catch((e: unknown) => e)) as ApiError
    expect(err.status).toBe(0)
    expect(err.code).toBe('network_error')
  })

  it('handles non-JSON error bodies', async () => {
    fetchMock.mockResolvedValue(new Response('bad gateway', { status: 502, statusText: 'Bad Gateway' }))
    const err = (await request('/things').catch((e: unknown) => e)) as ApiError
    expect(err.status).toBe(502)
    expect(err.code).toBe('http_502')
  })
})

describe('newIdempotencyKey', () => {
  it('returns a different key each call', () => {
    const a = newIdempotencyKey()
    const b = newIdempotencyKey()
    expect(a).not.toBe(b)
    expect(a).toMatch(/^[0-9a-f-]{36}$/)
  })
})
