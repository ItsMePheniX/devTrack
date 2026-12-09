import type { QueryClient } from '@tanstack/react-query'
import { qk } from './keys'

// After any change to a project's tasks, dependencies or jobs.
export function invalidateProject(qc: QueryClient, projectId: string): Promise<unknown> {
  return Promise.all([
    qc.invalidateQueries({ queryKey: qk.board(projectId) }),
    qc.invalidateQueries({ queryKey: qk.graph(projectId) }),
    qc.invalidateQueries({ queryKey: qk.projectJobs(projectId) }),
  ])
}
