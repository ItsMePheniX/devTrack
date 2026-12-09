import { useEffect, useRef } from 'react'
import { useSortable } from '@dnd-kit/react/sortable'
import type { Task } from '../../api/types'
import { cn } from '@/lib/utils'
import { tagText, type CardTag } from './state'

const TAG_STYLE = {
  ready: 'bg-emerald-950 text-emerald-300',
  blocked: 'bg-amber-950 text-amber-300',
  agent: 'bg-violet-950 text-violet-300',
  review: 'bg-sky-950 text-sky-300',
} as const

export function TaskCard({
  task, index, tag, focused, onOpen, onFocus,
}: {
  task: Task
  index: number
  tag: CardTag
  focused: boolean
  onOpen: (id: string) => void
  onFocus: (id: string) => void
}) {
  const { ref, isDragging } = useSortable({ id: task.id, index, group: task.status, type: 'item', accept: 'item' })
  const button = useRef<HTMLButtonElement>(null)

  useEffect(() => {
    if (focused) button.current?.focus()
  }, [focused])

  return (
    // The button is the only tab stop; explicit tabIndex/role stop dnd-kit adding its own.
    <li ref={ref} tabIndex={-1} role="listitem" className={cn(isDragging && 'opacity-50')}>
      <button
        ref={button}
        type="button"
        onClick={() => onOpen(task.id)}
        onFocus={() => onFocus(task.id)}
        aria-label={`${task.key} ${task.title}`}
        className={cn(
          'w-full rounded-md border bg-zinc-900 px-2.5 py-2 text-left text-sm outline-none focus-visible:border-ring',
          focused ? 'border-ring' : 'border-zinc-800 hover:border-zinc-700',
        )}
      >
        <span className="block font-mono text-[11px] text-zinc-500">
          {task.key} · {task.priority.toLowerCase()}
        </span>
        <span className="block text-zinc-100">{task.title}</span>
        {task.flags.length > 0 && (
          <span className="mt-1 block font-mono text-[11px] text-zinc-500">{task.flags.map((f) => `#${f}`).join(' ')}</span>
        )}
        {tag && <span className={cn('mt-1 inline-block rounded px-1.5 text-[11px]', TAG_STYLE[tag.kind])}>{tagText(tag)}</span>}
      </button>
    </li>
  )
}
