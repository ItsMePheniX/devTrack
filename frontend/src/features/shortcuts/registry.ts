export type ShortcutGroup = 'General' | 'Navigation' | 'Board' | 'Reviews'

export interface Shortcut {
  id: string
  keys: string
  label: string
  group: ShortcutGroup
  run: () => void
  hint?: boolean
  palette?: boolean
}

// One registry for the key listener, the ? sheet, the footer and the palette.
const entries = new Map<symbol, Shortcut>()
const listeners = new Set<() => void>()
let snapshot: Shortcut[] = []

function emit() {
  snapshot = [...entries.values()]
  listeners.forEach((l) => l())
}

export function registerShortcut(s: Shortcut): () => void {
  const token = Symbol(s.id)
  entries.set(token, s)
  emit()
  return () => {
    entries.delete(token)
    emit()
  }
}

export function getShortcuts(): Shortcut[] {
  return snapshot
}

export function subscribeShortcuts(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}
