import { useEffect, useRef, useSyncExternalStore } from 'react'
import { getShortcuts, registerShortcut, subscribeShortcuts, type Shortcut } from './registry'

// Registers while mounted. Re-registers only when ids, keys or labels change;
// run() always calls the latest closure.
export function useShortcuts(list: Shortcut[]): void {
  const ref = useRef(list)
  ref.current = list
  const signature = list.map((s) => `${s.id}|${s.keys}|${s.label}|${s.hint ? 1 : 0}`).join('\n')

  useEffect(() => {
    const offs = ref.current.map((s) =>
      registerShortcut({ ...s, run: () => ref.current.find((x) => x.id === s.id)?.run() }),
    )
    return () => offs.forEach((off) => off())
  }, [signature])
}

export function useRegisteredShortcuts(): Shortcut[] {
  return useSyncExternalStore(subscribeShortcuts, getShortcuts)
}
