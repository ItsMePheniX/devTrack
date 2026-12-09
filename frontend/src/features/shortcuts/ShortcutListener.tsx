import { useEffect } from 'react'
import { isTypingTarget, matchSequence, normalizeEvent } from './keys'
import { getShortcuts } from './registry'

const MODIFIER_KEYS = ['Shift', 'Meta', 'Control', 'Alt']

function overlayOpen(): boolean {
  return document.querySelector('dialog[open], [role="dialog"]') !== null
}

const INTERACTIVE = 'button, a[href], select, summary, [role="button"], [role="link"]'

// Enter and space activate focused controls; the shortcut must not steal them.
function activatesControl(chord: string, target: EventTarget | null): boolean {
  return (chord === 'enter' || chord === 'space') && target instanceof Element && target.closest(INTERACTIVE) !== null
}

export function ShortcutListener() {
  useEffect(() => {
    let pending: string | null = null
    let timer: number | undefined

    const onKey = (e: KeyboardEvent) => {
      // Chrome autofill fires keydown events with no key.
      if (!e.key) return
      if (e.defaultPrevented || e.repeat || MODIFIER_KEYS.includes(e.key)) return
      const chord = normalizeEvent(e)
      if (activatesControl(chord, e.target)) return
      // Plain keys never fire while typing or while a dialog is open; mod+ chords always can.
      if (!chord.startsWith('mod+') && (isTypingTarget(e.target) || overlayOpen())) return

      const shortcuts = getShortcuts()
      const result = matchSequence(pending, chord, shortcuts.map((s) => s.keys))
      window.clearTimeout(timer)
      pending = null

      if (result.kind === 'run') {
        e.preventDefault()
        // The most recently registered wins when two screens share a key.
        ;[...shortcuts].reverse().find((s) => s.keys === result.keys)?.run()
      } else if (result.kind === 'wait') {
        e.preventDefault()
        pending = result.pending
        timer = window.setTimeout(() => {
          pending = null
        }, 1000)
      }
    }

    document.addEventListener('keydown', onKey)
    return () => {
      document.removeEventListener('keydown', onKey)
      window.clearTimeout(timer)
    }
  }, [])
  return null
}
