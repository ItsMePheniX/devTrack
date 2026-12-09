import {
  OPEN_JOB_STATUSES, TASK_STATUSES,
  type Board, type BoardColumn, type Graph, type Job, type Task, type TaskStatus,
} from '../../api/types'

export const STATUS_LABEL: Record<TaskStatus, string> = {
  TODO: 'Todo',
  IN_PROGRESS: 'In progress',
  IN_REVIEW: 'Review',
  DONE: 'Done',
}

export function isStatus(v: unknown): v is TaskStatus {
  return typeof v === 'string' && (TASK_STATUSES as readonly string[]).includes(v)
}

export function normalizeColumns(board: Board): BoardColumn[] {
  return TASK_STATUSES.map((status) => {
    const tasks = board.columns.find((c) => c.status === status)?.tasks ?? []
    return { status, tasks: [...tasks].sort((a, b) => a.position - b.position) }
  })
}

export interface CardContext {
  ready: Set<string>
  statusById: Map<string, TaskStatus>
  keyById: Map<string, string>
  jobByTask: Map<string, Job>
}

export function buildCardContext(columns: BoardColumn[], graph?: Graph, jobs?: Job[]): CardContext {
  const statusById = new Map<string, TaskStatus>()
  const keyById = new Map<string, string>()
  for (const c of columns) {
    for (const t of c.tasks) {
      statusById.set(t.id, t.status)
      keyById.set(t.id, t.key)
    }
  }
  const jobByTask = new Map<string, Job>()
  for (const j of jobs ?? []) {
    if (!OPEN_JOB_STATUSES.includes(j.status)) continue
    const cur = jobByTask.get(j.task_id)
    if (!cur || cur.created_at < j.created_at) jobByTask.set(j.task_id, j)
  }
  return { ready: new Set(graph?.ready ?? []), statusById, keyById, jobByTask }
}

export type CardTag = { kind: 'review' } | { kind: 'agent' } | { kind: 'blocked'; by: string[] } | { kind: 'ready' } | null

export function cardTag(task: Task, ctx: CardContext): CardTag {
  if (task.status === 'DONE') return null
  const job = ctx.jobByTask.get(task.id)
  if (job?.status === 'awaiting_review') return { kind: 'review' }
  if (job) return { kind: 'agent' }
  const openBlockers = task.blocked_by.filter((id) => ctx.statusById.get(id) !== 'DONE')
  if (openBlockers.length > 0) return { kind: 'blocked', by: openBlockers.map((id) => ctx.keyById.get(id) ?? '?') }
  if (ctx.ready.has(task.id)) return { kind: 'ready' }
  return null
}

export function tagText(tag: Exclude<CardTag, null>): string {
  switch (tag.kind) {
    case 'blocked':
      return `blocked by ${tag.by.join(', ')}`
    case 'agent':
      return 'agent working'
    case 'review':
      return 'needs your review'
    case 'ready':
      return 'ready'
  }
}

const GAP = 1024

// Positions are floats; inserting between two cards takes the midpoint.
export function positionBetween(prev?: number, next?: number): number {
  if (prev === undefined && next === undefined) return GAP
  if (prev === undefined) return next! - GAP
  if (next === undefined) return prev + GAP
  return (prev + next) / 2
}

// toIndex is the card's index in the target column after it is removed from its old place.
export function applyMove(
  columns: BoardColumn[],
  taskId: string,
  toStatus: TaskStatus,
  toIndex: number,
): { columns: BoardColumn[]; position: number } {
  const task = columns.flatMap((c) => c.tasks).find((t) => t.id === taskId)
  if (!task) throw new Error(`task ${taskId} is not on the board`)
  const without = columns.map((c) => ({ ...c, tasks: c.tasks.filter((t) => t.id !== taskId) }))
  const target = without.find((c) => c.status === toStatus)!
  const index = Math.max(0, Math.min(toIndex, target.tasks.length))
  const position = positionBetween(target.tasks[index - 1]?.position, target.tasks[index]?.position)
  const moved: Task = { ...task, status: toStatus, position }
  return {
    position,
    columns: without.map((c) =>
      c.status === toStatus ? { ...c, tasks: [...c.tasks.slice(0, index), moved, ...c.tasks.slice(index)] } : c,
    ),
  }
}

export type FocusDir = 'up' | 'down' | 'left' | 'right'

export function moveFocus(columns: BoardColumn[], focusedId: string | null, dir: FocusDir): string | null {
  const first = columns.find((c) => c.tasks.length > 0)?.tasks[0]?.id ?? null
  if (!focusedId) return first
  const ci = columns.findIndex((c) => c.tasks.some((t) => t.id === focusedId))
  if (ci < 0) return first
  const tasks = columns[ci].tasks
  const ti = tasks.findIndex((t) => t.id === focusedId)
  if (dir === 'up') return tasks[Math.max(0, ti - 1)].id
  if (dir === 'down') return tasks[Math.min(tasks.length - 1, ti + 1)].id
  const step = dir === 'left' ? -1 : 1
  for (let j = ci + step; j >= 0 && j < columns.length; j += step) {
    const other = columns[j].tasks
    if (other.length > 0) return other[Math.min(ti, other.length - 1)].id
  }
  return focusedId
}
