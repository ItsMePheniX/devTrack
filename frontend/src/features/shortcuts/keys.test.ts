import { describe, expect, it } from 'vitest'
import { isTypingTarget, matchSequence, normalizeEvent } from './keys'

const ev = (key: string, mods: Partial<Record<'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey', boolean>> = {}) => ({
  key, metaKey: false, ctrlKey: false, altKey: false, shiftKey: false, ...mods,
})

describe('normalizeEvent', () => {
  it('lowercases plain keys', () => expect(normalizeEvent(ev('g'))).toBe('g'))
  it('maps meta and ctrl to mod', () => {
    expect(normalizeEvent(ev('k', { metaKey: true }))).toBe('mod+k')
    expect(normalizeEvent(ev('k', { ctrlKey: true }))).toBe('mod+k')
  })
  it('keeps shift for named keys and letters', () => {
    expect(normalizeEvent(ev('ArrowRight', { shiftKey: true }))).toBe('shift+arrowright')
    expect(normalizeEvent(ev('A', { shiftKey: true }))).toBe('shift+a')
  })
  it('drops shift for symbols it produced', () => expect(normalizeEvent(ev('?', { shiftKey: true }))).toBe('?'))
})

describe('matchSequence', () => {
  const keys = ['c', 'g b', 'g g', '?']
  it('runs a single-key shortcut', () => expect(matchSequence(null, 'c', keys)).toEqual({ kind: 'run', keys: 'c' }))
  it('waits after a sequence prefix', () => expect(matchSequence(null, 'g', keys)).toEqual({ kind: 'wait', pending: 'g' }))
  it('completes a sequence', () => expect(matchSequence('g', 'b', keys)).toEqual({ kind: 'run', keys: 'g b' }))
  it('swallows the key when the sequence breaks', () =>
    expect(matchSequence('g', 'c', keys)).toEqual({ kind: 'none' }))
  it('ignores unknown keys', () => expect(matchSequence(null, 'z', keys)).toEqual({ kind: 'none' }))
})

describe('isTypingTarget', () => {
  it('is true for inputs, textareas, selects and contenteditable', () => {
    expect(isTypingTarget(document.createElement('input'))).toBe(true)
    expect(isTypingTarget(document.createElement('textarea'))).toBe(true)
    expect(isTypingTarget(document.createElement('select'))).toBe(true)
    const div = document.createElement('div')
    div.contentEditable = 'true'
    expect(isTypingTarget(div)).toBe(true)
  })
  it('is false for buttons and the body', () => {
    expect(isTypingTarget(document.createElement('button'))).toBe(false)
    expect(isTypingTarget(document.body)).toBe(false)
  })
})
