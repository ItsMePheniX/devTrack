import { request } from './client'
import type { CreateTaskInput, Task, UpdateTaskInput } from './types'

const t = (id: string) => `/tasks/${encodeURIComponent(id)}`

export function createTask(projectId: string, input: CreateTaskInput, idempotencyKey: string): Promise<Task> {
  return request(`/projects/${encodeURIComponent(projectId)}/tasks`, { method: 'POST', body: input, idempotencyKey })
}

export function getTask(id: string): Promise<Task> {
  return request(t(id))
}

// PATCH needs the version the client last read; a stale one gets 409 version_conflict.
export function updateTask(id: string, input: UpdateTaskInput): Promise<Task> {
  return request(t(id), { method: 'PATCH', body: input })
}

export function deleteTask(id: string): Promise<void> {
  return request(t(id), { method: 'DELETE' })
}

export function addDependency(taskId: string, blockerId: string): Promise<Task> {
  return request(`${t(taskId)}/dependencies`, { method: 'POST', body: { blocker_id: blockerId } })
}

export function removeDependency(taskId: string, blockerId: string): Promise<void> {
  return request(`${t(taskId)}/dependencies/${encodeURIComponent(blockerId)}`, { method: 'DELETE' })
}
