import type { Task } from '../api/types'

let n = 0

export function task(over: Partial<Task> = {}): Task {
  n += 1
  return {
    id: `t${n}`, project_id: 'p', key: `API-${n}`, number: n, title: `Task ${n}`, description: '',
    status: 'TODO', priority: 'MEDIUM', position: n * 1024, flags: [], assignee_id: null, reporter_id: null,
    blocked_by: [], estimated_hours: null, actual_hours: null, due_date: null, version: 1,
    created_at: '2026-12-08T00:00:00Z', updated_at: '2026-12-08T00:00:00Z', ...over,
  }
}
