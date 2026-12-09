import { useQueries, useQuery } from '@tanstack/react-query'
import { listJobs } from '../../api/jobs'
import { qk } from '../../api/keys'
import { listProjects } from '../../api/projects'
import type { Job } from '../../api/types'

export function sortQueue(lists: Array<Job[] | undefined>): Job[] {
  return lists.flatMap((l) => l ?? []).sort((a, b) => a.updated_at.localeCompare(b.updated_at))
}

// v1: one request per project. A cross-project endpoint is out of scope.
export function useReviewQueue(slug: string): { jobs: Job[]; isPending: boolean; isError: boolean } {
  const projects = useQuery({ queryKey: qk.projects(slug), queryFn: () => listProjects(slug) })
  const results = useQueries({
    queries: (projects.data ?? []).map((p) => ({
      queryKey: qk.jobs(p.id, 'awaiting_review'),
      queryFn: () => listJobs(p.id, 'awaiting_review'),
      refetchInterval: 15_000,
    })),
  })
  return {
    jobs: sortQueue(results.map((r) => r.data)),
    isPending: projects.isPending || results.some((r) => r.isPending),
    isError: projects.isError || results.some((r) => r.isError),
  }
}
