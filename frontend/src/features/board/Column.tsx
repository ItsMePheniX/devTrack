import { useDroppable } from '@dnd-kit/react'
import type { BoardColumn } from '../../api/types'
import { cn } from '@/lib/utils'
import { STATUS_LABEL, cardTag, type CardContext } from './state'
import { TaskCard } from './TaskCard'

export function Column({
  column, ctx, focusedId, onOpen, onFocus,
}: {
  column: BoardColumn
  ctx: CardContext
  focusedId: string | null
  onOpen: (id: string) => void
  onFocus: (id: string) => void
}) {
  // Droppable so a card can land in an empty column.
  const { ref, isDropTarget } = useDroppable({ id: column.status, type: 'column', accept: 'item' })
  const label = STATUS_LABEL[column.status]
  return (
    <section aria-label={`${label} column`} className="flex min-h-0 flex-col rounded-lg bg-zinc-900/50 p-2">
      <h2 className="mb-2 flex justify-between px-1 text-xs text-zinc-400">
        <span>{label}</span>
        <span>{column.tasks.length}</span>
      </h2>
      <ul ref={ref} className={cn('min-h-16 flex-1 space-y-1.5 overflow-auto rounded', isDropTarget && 'bg-zinc-800/50')}>
        {column.tasks.map((t, i) => (
          <TaskCard key={t.id} task={t} index={i} tag={cardTag(t, ctx)} focused={t.id === focusedId} onOpen={onOpen} onFocus={onFocus} />
        ))}
      </ul>
    </section>
  )
}
