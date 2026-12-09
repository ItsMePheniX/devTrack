import { MarkerType, type Edge, type Node } from '@xyflow/react'
import { OPEN_JOB_STATUSES, type Graph, type GraphNode, type Job } from '../../api/types'

export type NodeState = 'done' | 'ready' | 'agent' | 'review' | 'waiting'
export type TaskNodeData = { key: string; title: string; state: NodeState }
export type TaskFlowNode = Node<TaskNodeData, 'task'>

export const COL_WIDTH = 240
export const ROW_HEIGHT = 90

export function nodeState(node: GraphNode, ready: Set<string>, job?: Job): NodeState {
  if (node.status === 'DONE') return 'done'
  if (job?.status === 'awaiting_review') return 'review'
  if (job) return 'agent'
  if (ready.has(node.id)) return 'ready'
  return 'waiting'
}

// The server already computed levels (topological depth); we only place them.
export function toFlow(graph: Graph, jobs: Job[]): { nodes: TaskFlowNode[]; edges: Edge[] } {
  const ready = new Set(graph.ready)
  const openJobs = new Map<string, Job>()
  for (const j of jobs) if (OPEN_JOB_STATUSES.includes(j.status)) openJobs.set(j.task_id, j)

  const rowInLevel = new Map<number, number>()
  const nodes = graph.nodes.map((n): TaskFlowNode => {
    const row = rowInLevel.get(n.level) ?? 0
    rowInLevel.set(n.level, row + 1)
    return {
      id: n.id,
      type: 'task',
      deletable: false, // Backspace must only remove edges, never delete a task
      position: { x: n.level * COL_WIDTH, y: row * ROW_HEIGHT },
      data: { key: n.key, title: n.title, state: nodeState(n, ready, openJobs.get(n.id)) },
    }
  })
  const edges: Edge[] = graph.edges.map((e) => ({
    id: `${e.blocker_id}->${e.blocked_id}`,
    source: e.blocker_id,
    target: e.blocked_id,
    markerEnd: { type: MarkerType.ArrowClosed },
  }))
  return { nodes, edges }
}

export type DepPair = { blocked: string; blocker: string }

// Dragging from A's source handle to B's target handle means B is blocked by A.
export function connectionToDep(c: { source: string | null; target: string | null }): DepPair | null {
  if (!c.source || !c.target || c.source === c.target) return null
  return { blocked: c.target, blocker: c.source }
}

export function edgeToDep(e: { source: string; target: string }): DepPair {
  return { blocked: e.target, blocker: e.source }
}
