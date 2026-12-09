import { useDroppable } from '@dnd-kit/react'
import { cn } from '@/lib/utils'
import { Kbd } from '../../ui/Kbd'

export const AGENT_ZONE_ID = 'agent-zone'

export function AgentDropZone() {
  const { ref, isDropTarget } = useDroppable({ id: AGENT_ZONE_ID, type: 'agent', accept: 'item' })
  return (
    <div
      ref={ref}
      className={cn(
        'rounded-lg border border-dashed p-3 text-center text-sm',
        isDropTarget ? 'border-violet-500 bg-violet-950/40 text-violet-200' : 'border-zinc-700 text-zinc-500',
      )}
    >
      Drop a card here to hand it to an agent, or press <Kbd>a</Kbd> on a focused card
    </div>
  )
}
