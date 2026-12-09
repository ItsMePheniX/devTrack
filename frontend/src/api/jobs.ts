import { request } from './client'
import type { CreateJobInput, Job, JobStatus, ReviewDecision } from './types'

export function listJobs(projectId: string, status?: JobStatus): Promise<Job[]> {
  const q = status ? `?status=${encodeURIComponent(status)}` : ''
  return request(`/projects/${encodeURIComponent(projectId)}/agent-jobs${q}`)
}

export function createJob(taskId: string, input: CreateJobInput, idempotencyKey: string): Promise<Job> {
  return request(`/tasks/${encodeURIComponent(taskId)}/agent-jobs`, { method: 'POST', body: input, idempotencyKey })
}

// A note is required for request_changes (the server returns 422 otherwise).
export function reviewJob(id: string, decision: ReviewDecision, note: string): Promise<Job> {
  return request(`/agent-jobs/${encodeURIComponent(id)}/review`, { method: 'POST', body: { decision, note } })
}
