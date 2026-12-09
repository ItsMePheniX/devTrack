import { describe, expect, it } from 'vitest'
import { task } from '../../test/factories'
import { applySaved, blockerOptions, changedFields, mergeServer } from './TaskDrawer'

describe('blockerOptions', () => {
  it('offers every other task that is not already a blocker', () => {
    const a = task()
    const b = task()
    const c = task()
    const t = task({ blocked_by: [a.id] })
    expect(blockerOptions([a, b, c, t], t).map((x) => x.id)).toEqual([b.id, c.id])
  })
})

describe('form merge helpers', () => {
  const base = { title: 'T', description: 'D', priority: 'MEDIUM' as const }

  it('changedFields lists only fields that differ from saved', () => {
    expect(changedFields({ local: { ...base, title: 'X' }, saved: base })).toEqual({ title: 'X' })
    expect(changedFields({ local: base, saved: base })).toEqual({})
  })

  it('mergeServer takes server values only for untouched fields', () => {
    const s = mergeServer({ local: { ...base, title: 'Mine' }, saved: base }, { title: 'Theirs', description: 'D2', priority: 'HIGH' })
    expect(s.local).toEqual({ title: 'Mine', description: 'D2', priority: 'HIGH' })
    expect(s.saved).toEqual({ title: 'T', description: 'D2', priority: 'HIGH' })
  })

  it('applySaved keeps text typed during the save', () => {
    const s = applySaved(
      { local: { ...base, title: 'Sent plus more' }, saved: base },
      { title: 'Sent' },
      { title: 'Sent', description: 'D', priority: 'MEDIUM' },
    )
    expect(s.local.title).toBe('Sent plus more')
    expect(s.saved.title).toBe('Sent')
  })
})
