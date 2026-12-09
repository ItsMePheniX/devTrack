import { describe, expect, it } from 'vitest'
import { formatChord } from './Kbd'

describe('formatChord', () => {
  it('names modifiers per platform', () => {
    expect(formatChord('mod+k', true)).toBe('Cmd k')
    expect(formatChord('mod+k', false)).toBe('Ctrl k')
  })
  it('uses arrows and names for special keys', () => {
    expect(formatChord('shift+arrowright', true)).toBe('Shift →')
    expect(formatChord('enter', true)).toBe('Enter')
    expect(formatChord('escape', true)).toBe('Esc')
  })
  it('leaves plain keys alone', () => {
    expect(formatChord('g', true)).toBe('g')
    expect(formatChord('?', true)).toBe('?')
  })
})
