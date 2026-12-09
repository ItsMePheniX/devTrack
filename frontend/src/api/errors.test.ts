import { describe, expect, it } from 'vitest'
import { ApiError, describeError, isRetryable } from './errors'

describe('describeError', () => {
  it('explains network failures', () => {
    expect(describeError(new ApiError(0, 'network_error', 'x'))).toBe(
      "Couldn't reach the server. Check your connection and try again.",
    )
  })
  it('explains forbidden', () => {
    expect(describeError(new ApiError(403, 'forbidden', 'x'))).toBe("You can't do this in this workspace.")
  })
  it('explains load shedding', () => {
    expect(describeError(new ApiError(503, 'overloaded', 'x'))).toBe('The server is busy. Try again in a moment.')
    expect(describeError(new ApiError(429, 'too_many_requests', 'x'))).toBe('The server is busy. Try again in a moment.')
  })
  it('shows the server message for rate limits, which says what was limited', () => {
    expect(
      describeError(new ApiError(429, 'rate_limited', 'too many failed sign-in attempts for this account, try again later')),
    ).toBe('Too many failed sign-in attempts for this account, try again later')
  })
  it('hides server internals', () => {
    expect(describeError(new ApiError(500, 'internal_error', 'internal server error'))).toBe(
      'Something went wrong on the server. Try again.',
    )
  })
  it('capitalizes the server message for other errors', () => {
    expect(describeError(new ApiError(409, 'dependency_cycle', 'this dependency would create a cycle'))).toBe(
      'This dependency would create a cycle',
    )
  })
  it('handles non-API errors', () => {
    expect(describeError(new Error('boom'))).toBe('Something went wrong. Try again.')
  })
})

describe('isRetryable', () => {
  it('retries network errors, 429 and 503 only', () => {
    expect(isRetryable(new ApiError(0, 'network_error', ''))).toBe(true)
    expect(isRetryable(new ApiError(429, '', ''))).toBe(true)
    expect(isRetryable(new ApiError(503, '', ''))).toBe(true)
    expect(isRetryable(new ApiError(500, '', ''))).toBe(false)
    expect(isRetryable(new ApiError(409, '', ''))).toBe(false)
    expect(isRetryable(new Error('x'))).toBe(false)
  })
  it('never retries a rate limit: each retry would use up more of the budget', () => {
    expect(isRetryable(new ApiError(429, 'rate_limited', ''))).toBe(false)
  })
})
