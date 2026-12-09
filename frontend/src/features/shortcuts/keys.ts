type KeyLike = Pick<KeyboardEvent, 'key' | 'metaKey' | 'ctrlKey' | 'altKey' | 'shiftKey'>

// "mod+k", "shift+arrowright", "g", "?". Shift is kept only where it isn't
// already part of the character (so "?" stays "?", not "shift+?").
export function normalizeEvent(e: KeyLike): string {
  const parts: string[] = []
  if (e.metaKey || e.ctrlKey) parts.push('mod')
  if (e.altKey) parts.push('alt')
  if (e.shiftKey && (e.key.length > 1 || /^[a-z]$/i.test(e.key))) parts.push('shift')
  parts.push(e.key === ' ' ? 'space' : e.key.toLowerCase())
  return parts.join('+')
}

export type MatchResult = { kind: 'run'; keys: string } | { kind: 'wait'; pending: string } | { kind: 'none' }

export function matchSequence(pending: string | null, chord: string, all: readonly string[]): MatchResult {
  const tryWith = (seq: string): MatchResult => {
    if (all.includes(seq)) return { kind: 'run', keys: seq }
    if (all.some((k) => k.startsWith(seq + ' '))) return { kind: 'wait', pending: seq }
    return { kind: 'none' }
  }
  // A broken sequence is swallowed: the second key never falls back to its single-key shortcut.
  if (pending) return tryWith(`${pending} ${chord}`)
  return tryWith(chord)
}

export function isTypingTarget(target: EventTarget | null): boolean {
  if (!(target instanceof HTMLElement)) return false
  return (
    target.isContentEditable ||
    target.contentEditable === 'true' ||
    target.getAttribute('contenteditable') === 'true' ||
    ['INPUT', 'TEXTAREA', 'SELECT'].includes(target.tagName)
  )
}
