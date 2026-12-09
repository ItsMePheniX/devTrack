import { describe, expect, it } from 'vitest'
import { safeRedirect } from './redirect'

describe('safeRedirect', () => {
  it('keeps same-site paths', () => {
    expect(safeRedirect('/w/acme/p/1/board?task=2')).toBe('/w/acme/p/1/board?task=2')
  })
  it('falls back to / for missing, external or protocol-relative targets', () => {
    expect(safeRedirect(undefined)).toBe('/')
    expect(safeRedirect('https://evil.test')).toBe('/')
    expect(safeRedirect('//evil.test')).toBe('/')
    expect(safeRedirect('/login')).toBe('/')
    expect(safeRedirect('/\\evil.test')).toBe('/')
    expect(safeRedirect('/auth/callback')).toBe('/')
  })
})
