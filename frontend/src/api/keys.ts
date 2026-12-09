import type { JobStatus } from './types'

// Every query key in the app comes from here, so invalidation can't miss one.
export const qk = {
  me: ['me'] as const,
  profile: ['profile'] as const,
  authProviders: ['auth', 'providers'] as const,
  workspace: (slug: string) => ['workspace', slug] as const,
  projects: (slug: string) => ['projects', slug] as const,
  members: (slug: string) => ['members', slug] as const,
  board: (projectId: string) => ['board', projectId] as const,
  graph: (projectId: string) => ['graph', projectId] as const,
  task: (taskId: string) => ['task', taskId] as const,
  comments: (taskId: string) => ['comments', taskId] as const,
  allJobs: ['jobs'] as const,
  projectJobs: (projectId: string) => ['jobs', projectId] as const,
  jobs: (projectId: string, status: JobStatus | 'all') => ['jobs', projectId, status] as const,
}
