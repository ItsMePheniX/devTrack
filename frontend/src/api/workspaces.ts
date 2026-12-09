import { request } from './client'
import type { AgentKeyResponse, Member, Workspace } from './types'

const ws = (slug: string) => `/workspaces/${encodeURIComponent(slug)}`

export function getWorkspace(slug: string): Promise<Workspace> {
  return request(ws(slug))
}

export function listMembers(slug: string): Promise<Member[]> {
  return request(`${ws(slug)}/members`)
}

export function createAgent(slug: string, name: string, idempotencyKey: string): Promise<AgentKeyResponse> {
  return request(`${ws(slug)}/agents`, { method: 'POST', body: { name }, idempotencyKey })
}

export function rotateAgentKey(slug: string, agentId: string): Promise<AgentKeyResponse> {
  return request(`${ws(slug)}/agents/${encodeURIComponent(agentId)}/rotate-key`, { method: 'POST' })
}
