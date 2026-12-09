import { useCallback } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { describeError, isApiError } from '../../api/errors'
import { listJobs } from '../../api/jobs'
import { qk } from '../../api/keys'
import { getBoard, getGraph } from '../../api/projects'
import { updateTask } from '../../api/tasks'
import type { Board, BoardColumn, Job, Task, TaskStatus } from '../../api/types'
import { applyMove, normalizeColumns } from './state'

export function useBoard(projectId: string) {
  return useQuery({ queryKey: qk.board(projectId), queryFn: () => getBoard(projectId) })
}

export function useGraph(projectId: string) {
  return useQuery({ queryKey: qk.graph(projectId), queryFn: () => getGraph(projectId) })
}

// No server push yet: poll while an agent is queued or running, otherwise don't.
export function jobsRefetchInterval(jobs: Job[] | undefined): number | false {
  return jobs?.some((j) => j.status === 'queued' || j.status === 'running') ? 5000 : false
}

export function useProjectJobs(projectId: string) {
  return useQuery({
    queryKey: qk.jobs(projectId, 'all'),
    queryFn: () => listJobs(projectId),
    refetchInterval: (q) => jobsRefetchInterval(q.state.data),
  })
}

export function moveErrorMessage(err: unknown, key: string): string {
  if (isApiError(err) && err.code === 'version_conflict') return `${key} was changed by someone else. The board has been reloaded.`
  if (isApiError(err) && err.code === 'task_blocked') return `${key} has blockers that aren't done yet.`
  return describeError(err)
}

interface MoveVars {
  task: Task
  status: TaskStatus
  position: number
  columns: BoardColumn[]
  // Settles when the previous move of this task has settled; release() lets the next one go.
  after: Promise<void>
  release: () => void
}

function replaceTask(board: Board, updated: Task): Board {
  return {
    ...board,
    columns: board.columns.map((c) => ({
      ...c,
      tasks: c.status === updated.status
        ? [...c.tasks.filter((t) => t.id !== updated.id), updated].sort((a, b) => a.position - b.position)
        : c.tasks.filter((t) => t.id !== updated.id),
    })),
  }
}

function findTask(board: Board, id: string): Task | undefined {
  return board.columns.flatMap((c) => c.tasks).find((t) => t.id === id)
}

// Puts one task back at its old status, position and version; every other task stays as it is.
function restoreTask(board: Board, previous: Task): Board {
  return replaceTask(
    { ...board, columns: board.columns.map((c) => ({ ...c, tasks: c.tasks.filter((t) => t.id !== previous.id) })) },
    previous,
  )
}

function setVersion(board: Board, updated: Task): Board {
  return {
    ...board,
    columns: board.columns.map((c) => ({
      ...c,
      tasks: c.tasks.map((t) => (t.id === updated.id ? { ...t, version: updated.version } : t)),
    })),
  }
}

// Task id -> a promise that settles when the last queued move of that task has fully settled
// (its onSuccess or onError has updated the board). Module-level so a remounted board still waits.
const moveChains = new Map<string, Promise<void>>()

// Queues a move behind the previous one of the same task. Call release() once the move has settled.
function queueMove(taskId: string): { after: Promise<void>; release: () => void } {
  const after = moveChains.get(taskId) ?? Promise.resolve()
  let release!: () => void
  const gate = new Promise<void>((r) => (release = r))
  moveChains.set(taskId, gate)
  void gate.then(() => {
    if (moveChains.get(taskId) === gate) moveChains.delete(taskId)
  })
  return { after, release }
}

export function useMoveTask(projectId: string) {
  const qc = useQueryClient()
  const key = qk.board(projectId)
  const mutationKey = ['moveTask', projectId] as const

  const mutation = useMutation<Task, unknown, MoveVars, { previous?: Task }>({
    mutationKey,
    meta: { silent: true },
    // Moves of one task run one after another, each with the version the previous one stored;
    // otherwise a quick second move sends the old version and gets a false version_conflict.
    mutationFn: async (v) => {
      await v.after
      const board = qc.getQueryData<Board>(key)
      const version = (board && findTask(board, v.task.id)?.version) ?? v.task.version
      return updateTask(v.task.id, { version, status: v.status, position: v.position })
    },
    onMutate: async (v) => {
      await qc.cancelQueries({ queryKey: key })
      const board = qc.getQueryData<Board>(key)
      const previous = board ? findTask(board, v.task.id) : undefined
      if (board) qc.setQueryData<Board>(key, { ...board, columns: v.columns })
      return { previous }
    },
    onSuccess: (updated) => {
      // Store the new version right away; the chained next move of this task reads it.
      const board = qc.getQueryData<Board>(key)
      if (!board) return
      const laterMoves = qc
        .getMutationCache()
        .findAll({ mutationKey, status: 'pending' })
        .filter((m) => (m.state.variables as MoveVars | undefined)?.task.id === updated.id).length > 1
      // A later move of the same task is still optimistic on the board: keep its column, take the version.
      qc.setQueryData<Board>(key, laterMoves ? setVersion(board, updated) : replaceTask(board, updated))
    },
    onError: (err, v, ctx) => {
      // Roll back only this task so other in-flight moves keep their optimistic state.
      const board = qc.getQueryData<Board>(key)
      if (board && ctx?.previous) {
        // Keep a newer version an earlier chained move of this task stored meanwhile.
        const version = Math.max(ctx.previous.version, findTask(board, ctx.previous.id)?.version ?? 0)
        qc.setQueryData<Board>(key, restoreTask(board, { ...ctx.previous, version }))
      }
      if (isApiError(err) && err.code === 'version_conflict') void qc.invalidateQueries({ queryKey: key })
      toast.error(moveErrorMessage(err, v.task.key))
    },
    onSettled: (_data, _err, v) => {
      v.release()
      // Refetching while another move is in flight would revert its optimistic card.
      if (qc.isMutating({ mutationKey }) > 1) return
      void qc.invalidateQueries({ queryKey: key })
      void qc.invalidateQueries({ queryKey: qk.graph(projectId) })
    },
  })

  const move = useCallback(
    (task: Task, status: TaskStatus, index: number) => {
      const board = qc.getQueryData<Board>(key)
      if (!board) return
      const { columns, position } = applyMove(normalizeColumns(board), task.id, status, index)
      mutation.mutate({ task, status, position, columns, ...queueMove(task.id) })
    },
    // mutation.mutate is stable; key is derived from projectId.
    [qc, projectId, mutation.mutate],
  )

  return { move, isPending: mutation.isPending }
}
