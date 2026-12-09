import { describe, expect, it } from 'vitest'
import type { Graph, Job } from '../../api/types'
import { COL_WIDTH, ROW_HEIGHT, connectionToDep, edgeToDep, toFlow } from './layout'

const graph: Graph = {
  nodes: [
    { id: 'a', key: 'API-1', title: 'A', status: 'DONE', level: 0 },
    { id: 'b', key: 'API-2', title: 'B', status: 'TODO', level: 0 },
    { id: 'c', key: 'API-3', title: 'C', status: 'TODO', level: 1 },
    { id: 'd', key: 'API-4', title: 'D', status: 'TODO', level: 1 },
  ],
  edges: [
    { blocker_id: 'a', blocked_id: 'c' },
    { blocker_id: 'b', blocked_id: 'd' },
  ],
  ready: ['b', 'c'],
}

describe('toFlow', () => {
  it('places nodes in columns by level and rows by order', () => {
    const { nodes } = toFlow(graph, [])
    expect(nodes.map((n) => [n.id, n.position.x, n.position.y])).toEqual([
      ['a', 0, 0],
      ['b', 0, ROW_HEIGHT],
      ['c', COL_WIDTH, 0],
      ['d', COL_WIDTH, ROW_HEIGHT],
    ])
  })

  it('derives node state from status, jobs and the ready set', () => {
    const jobs = [{ task_id: 'c', status: 'running', created_at: '' } as Job]
    const states = Object.fromEntries(toFlow(graph, jobs).nodes.map((n) => [n.id, n.data.state]))
    expect(states).toEqual({ a: 'done', b: 'ready', c: 'agent', d: 'waiting' })
  })

  it('points edges from blocker to blocked', () => {
    const { edges } = toFlow(graph, [])
    expect(edges.map((e) => [e.id, e.source, e.target])).toEqual([
      ['a->c', 'a', 'c'],
      ['b->d', 'b', 'd'],
    ])
  })
})

describe('dependency mapping', () => {
  it('connection source is the blocker, target is blocked', () => {
    expect(connectionToDep({ source: 'a', target: 'b' })).toEqual({ blocked: 'b', blocker: 'a' })
  })
  it('ignores self connections and incomplete ones', () => {
    expect(connectionToDep({ source: 'a', target: 'a' })).toBeNull()
    expect(connectionToDep({ source: null, target: 'a' })).toBeNull()
  })
  it('maps a deleted edge back to blocker and blocked', () => {
    expect(edgeToDep({ source: 'a', target: 'c' })).toEqual({ blocked: 'c', blocker: 'a' })
  })
  it('marks nodes undeletable', () => {
    expect(toFlow(graph, []).nodes.every((n) => n.deletable === false)).toBe(true)
  })
})
