import { describe, expect, it } from 'vitest'
import { capitalize, validateHandoff } from './HandoffModal'

describe('validateHandoff', () => {
  it('accepts a valid handoff', () => {
    expect(validateHandoff({ agentId: 'a', rules: '', maxAttempts: 3 })).toEqual({})
  })
  it('requires an agent', () => {
    expect(validateHandoff({ agentId: '', rules: '', maxAttempts: 3 }).agent_id).toBe('Pick an agent')
  })
  it('keeps attempts between 1 and 10', () => {
    expect(validateHandoff({ agentId: 'a', rules: '', maxAttempts: 0 }).max_attempts).toBe('Use a whole number from 1 to 10')
    expect(validateHandoff({ agentId: 'a', rules: '', maxAttempts: 11 }).max_attempts).toBe('Use a whole number from 1 to 10')
    expect(validateHandoff({ agentId: 'a', rules: '', maxAttempts: 2.5 }).max_attempts).toBe('Use a whole number from 1 to 10')
  })
  it('limits rules to 10,000 characters', () => {
    expect(validateHandoff({ agentId: 'a', rules: 'x'.repeat(10_001), maxAttempts: 3 }).rules).toBe('Keep rules under 10,000 characters')
  })
})

describe('capitalize', () => {
  it('upper-cases only the first letter', () => {
    expect(capitalize('agent queue is full')).toBe('Agent queue is full')
    expect(capitalize('')).toBe('')
  })
})
