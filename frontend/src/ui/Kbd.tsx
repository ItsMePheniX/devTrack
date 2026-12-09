import type { ReactNode } from 'react'

const NAMES: Record<string, string> = {
  shift: 'Shift',
  alt: 'Alt',
  arrowright: '→',
  arrowleft: '←',
  arrowup: '↑',
  arrowdown: '↓',
  enter: 'Enter',
  escape: 'Esc',
  backspace: 'Backspace',
  space: 'Space',
}

function isMac(): boolean {
  return typeof navigator !== 'undefined' && /Mac|iPhone|iPad/.test(navigator.platform)
}

export function formatChord(chord: string, mac = isMac()): string {
  return chord
    .split('+')
    .map((p) => (p === 'mod' ? (mac ? 'Cmd' : 'Ctrl') : (NAMES[p] ?? p)))
    .join(' ')
}

export function Kbd({ children }: { children: ReactNode }) {
  return (
    <kbd className="rounded border border-zinc-700 px-1 font-mono text-[11px] text-zinc-400">{children}</kbd>
  )
}

export function KeyCombo({ keys }: { keys: string }) {
  return (
    <span className="inline-flex gap-0.5">
      {keys.split(' ').map((chord, i) => (
        <Kbd key={i}>{formatChord(chord)}</Kbd>
      ))}
    </span>
  )
}
