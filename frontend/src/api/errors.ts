// ApiError mirrors the backend's httpx.Error: {code, message, fields}.
// status 0 means the request never reached the server.
export class ApiError extends Error {
  readonly status: number
  readonly code: string
  readonly fields: Record<string, string>
  readonly requestId?: string

  constructor(status: number, code: string, message: string, fields: Record<string, string> = {}, requestId?: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.code = code
    this.fields = fields
    this.requestId = requestId
  }
}

export function isApiError(e: unknown): e is ApiError {
  return e instanceof ApiError
}

// "rate_limited" (sign-in limits) is a 429 that must not be retried: each
// retry would use up more of the caller's budget.
export function isRetryable(e: unknown): boolean {
  return isApiError(e) && e.code !== 'rate_limited' && (e.status === 0 || e.status === 429 || e.status === 503)
}

export function describeError(e: unknown): string {
  if (!isApiError(e)) return 'Something went wrong. Try again.'
  if (e.status === 0) return "Couldn't reach the server. Check your connection and try again."
  if (e.status === 403) return "You can't do this in this workspace."
  if (e.code === 'rate_limited') return capitalize(e.message)
  if (e.status === 429 || e.status === 503) return 'The server is busy. Try again in a moment.'
  if (e.status >= 500) return 'Something went wrong on the server. Try again.'
  return capitalize(e.message)
}

function capitalize(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}
