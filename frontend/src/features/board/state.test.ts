import { describe, expect, it } from 'vitest'
import type { Board, BoardColumn, Graph, Job, Task, TaskStatus } from '../../api/types'
import { task } from '../../test/factories'
import { applyMove, buildCardContext, cardTag, moveFocus, normalizeColumns, positionBetween, tagText } from './state'

function job(over: Partial<Job>): Job {
  return {
    id: 'j', project_id: 'p', task_id: 't', agent_id: 'a', requested_by: 'u', rules: '', status: 'queued',
    result: null, review_note: null, attempts: 0, max_attempts: 3, lease_expires_at: null,
    created_at: '2026-12-08T00:00:00Z', updated_at: '2026-12-08T00:00:00Z', ...over,
  }
}

const cols = (byStatus: Partial<Record<TaskStatus, Task[]>>): BoardColumn[] =>
  (['TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE'] as const).map((status) => ({ status, tasks: byStatus[status] ?? [] }))

describe('normalizeColumns', () => {
  it('returns all four columns in order with tasks sorted by position', () => {
    const a = task({ position: 2 })
    const b = task({ position: 1 })
    const board = { project: {} as Board['project'], columns: [{ status: 'TODO', tasks: [a, b] }] } as Board
    const out = normalizeColumns(board)
    expect(out.map((c) => c.status)).toEqual(['TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE'])
    expect(out[0].tasks.map((t) => t.id)).toEqual([b.id, a.id])
  })
})

describe('cardTag', () => {
  const done = task({ status: 'DONE' })
  const open = task()
  const graph: Graph = { nodes: [], edges: [], ready: [] }

  it('marks review before agent before blocked before ready', () => {
    const t = task({ blocked_by: [open.id] })
    const columns = cols({ TODO: [t, open], DONE: [done] })
    expect(cardTag(t, buildCardContext(columns, graph, [job({ task_id: t.id, status: 'awaiting_review' })]))).toEqual({ kind: 'review' })
    expect(cardTag(t, buildCardContext(columns, graph, [job({ task_id: t.id, status: 'running' })]))).toEqual({ kind: 'agent' })
    expect(cardTag(t, buildCardContext(columns, graph, []))).toEqual({ kind: 'blocked', by: [open.key] })
  })

  it('ignores blockers that are done and closed jobs', () => {
    const t = task({ blocked_by: [done.id] })
    const ctx = buildCardContext(cols({ TODO: [t], DONE: [done] }), { ...graph, ready: [t.id] }, [job({ task_id: t.id, status: 'approved' })])
    expect(cardTag(t, ctx)).toEqual({ kind: 'ready' })
  })

  it('returns null for done tasks', () => {
    expect(cardTag(done, buildCardContext(cols({ DONE: [done] }), { ...graph, ready: [done.id] }))).toBeNull()
  })

  it('formats tags', () => {
    expect(tagText({ kind: 'blocked', by: ['API-1', 'API-2'] })).toBe('blocked by API-1, API-2')
    expect(tagText({ kind: 'review' })).toBe('needs your review')
    expect(tagText({ kind: 'agent' })).toBe('agent working')
    expect(tagText({ kind: 'ready' })).toBe('ready')
  })
})

describe('positionBetween', () => {
  it('handles empty, top, bottom and middle', () => {
    expect(positionBetween()).toBe(1024)
    expect(positionBetween(undefined, 1024)).toBe(0)
    expect(positionBetween(1024, undefined)).toBe(2048)
    expect(positionBetween(1024, 2048)).toBe(1536)
  })
})

describe('applyMove', () => {
  it('moves a card to another column at an index', () => {
    const a = task({ position: 1024 })
    const b = task({ status: 'IN_PROGRESS', position: 1024 })
    const c = task({ status: 'IN_PROGRESS', position: 2048 })
    const { columns, position } = applyMove(cols({ TODO: [a], IN_PROGRESS: [b, c] }), a.id, 'IN_PROGRESS', 1)
    expect(position).toBe(1536)
    expect(columns[0].tasks).toEqual([])
    expect(columns[1].tasks.map((t) => t.id)).toEqual([b.id, a.id, c.id])
    expect(columns[1].tasks[1].status).toBe('IN_PROGRESS')
  })

  it('reorders within a column', () => {
    const a = task({ position: 1024 })
    const b = task({ position: 2048 })
    const { columns, position } = applyMove(cols({ TODO: [a, b] }), a.id, 'TODO', 1)
    expect(columns[0].tasks.map((t) => t.id)).toEqual([b.id, a.id])
    expect(position).toBe(3072)
  })

  it('clamps out-of-range indexes', () => {
    const a = task()
    const { columns } = applyMove(cols({ TODO: [a] }), a.id, 'DONE', 99)
    expect(columns[3].tasks.map((t) => t.id)).toEqual([a.id])
  })
})

describe('moveFocus', () => {
  const a = task()
  const b = task()
  const c = task({ status: 'IN_REVIEW' })
  const columns = cols({ TODO: [a, b], IN_REVIEW: [c] })

  it('starts at the first card', () => expect(moveFocus(columns, null, 'down')).toBe(a.id))
  it('moves within a column and stops at the ends', () => {
    expect(moveFocus(columns, a.id, 'down')).toBe(b.id)
    expect(moveFocus(columns, b.id, 'down')).toBe(b.id)
    expect(moveFocus(columns, a.id, 'up')).toBe(a.id)
  })
  it('skips empty columns when moving sideways', () => {
    expect(moveFocus(columns, b.id, 'right')).toBe(c.id)
    expect(moveFocus(columns, c.id, 'left')).toBe(a.id)
    expect(moveFocus(columns, c.id, 'right')).toBe(c.id)
  })
})
