import { request } from './client'
import type { Board, CreateProjectInput, Graph, Project } from './types'

export function listProjects(slug: string): Promise<Project[]> {
  return request(`/workspaces/${encodeURIComponent(slug)}/projects`)
}

export function createProject(slug: string, input: CreateProjectInput, idempotencyKey: string): Promise<Project> {
  return request(`/workspaces/${encodeURIComponent(slug)}/projects`, { method: 'POST', body: input, idempotencyKey })
}

export function getBoard(projectId: string): Promise<Board> {
  return request(`/projects/${encodeURIComponent(projectId)}/board`)
}

export function getGraph(projectId: string): Promise<Graph> {
  return request(`/projects/${encodeURIComponent(projectId)}/graph`)
}
