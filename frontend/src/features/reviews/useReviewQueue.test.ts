import { describe, expect, it } from 'vitest'
import type { Job } from '../../api/types'
import { sortQueue } from './useReviewQueue'

const j = (id: string, updated_at: string) => ({ id, updated_at }) as Job

describe('sortQueue', () => {
  it('merges per-project lists, oldest first, skipping missing ones', () => {
    const out = sortQueue([[j('b', '2026-12-08T10:00:00Z')], undefined, [j('a', '2026-12-08T09:00:00Z'), j('c', '2026-12-08T11:00:00Z')]])
    expect(out.map((x) => x.id)).toEqual(['a', 'b', 'c'])
  })
})
