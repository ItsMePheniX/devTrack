import { Handle, Position, type NodeProps } from '@xyflow/react'
import { cn } from '@/lib/utils'
import type { NodeState, TaskFlowNode } from './layout'

const STYLE: Record<NodeState, string> = {
  done: 'border-zinc-800 bg-zinc-900 text-zinc-500',
  ready: 'border-emerald-700 bg-emerald-950 text-emerald-200',
  agent: 'border-violet-700 bg-violet-950 text-violet-200',
  review: 'border-sky-700 bg-sky-950 text-sky-200',
  waiting: 'border-zinc-700 bg-zinc-900 text-zinc-300',
}

const LABEL: Record<NodeState, string> = {
  done: 'done',
  ready: 'ready',
  agent: 'agent working',
  review: 'needs your review',
  waiting: 'blocked',
}

export function TaskNode({ data }: NodeProps<TaskFlowNode>) {
  return (
    <div className={cn('w-48 rounded-md border px-3 py-2 text-xs', STYLE[data.state])}>
      <Handle type="target" position={Position.Left} />
      <div className="font-mono text-[11px] opacity-80">{data.key}</div>
      <div className="truncate">{data.title}</div>
      <div className="mt-0.5 opacity-70">{LABEL[data.state]}</div>
      <Handle type="source" position={Position.Right} />
    </div>
  )
}
