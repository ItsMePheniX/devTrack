import { request } from './client'
import type { Comment } from './types'

export function listComments(taskId: string): Promise<Comment[]> {
  return request(`/tasks/${encodeURIComponent(taskId)}/comments`)
}

export function createComment(taskId: string, content: string, idempotencyKey: string): Promise<Comment> {
  return request(`/tasks/${encodeURIComponent(taskId)}/comments`, { method: 'POST', body: { content }, idempotencyKey })
}
