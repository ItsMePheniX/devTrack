// Mirrors backend/internal/handlers/dto.go. Update both in the same commit.
export type UUID = string

export type UserKind = 'human' | 'agent'
export interface User {
  id: UUID
  kind: UserKind
  email?: string
  full_name: string
  avatar_url?: string
  created_at: string
}

export type WorkspaceKind = 'personal' | 'team'
export type Role = 'owner' | 'admin' | 'member' | 'agent'
export interface Workspace {
  id: UUID
  slug: string
  name: string
  kind: WorkspaceKind
  owner_id: UUID
  role?: Role
  created_at: string
}

export interface Member {
  user_id: UUID
  kind: UserKind
  email?: string
  full_name: string
  role: Role
  joined_at: string
}

export interface Project {
  id: UUID
  workspace_id: UUID
  key: string
  name: string
  description: string
  owner_id: UUID
  created_at: string
  updated_at: string
}

export const TASK_STATUSES = ['TODO', 'IN_PROGRESS', 'IN_REVIEW', 'DONE'] as const
export type TaskStatus = (typeof TASK_STATUSES)[number]
export const PRIORITIES = ['LOW', 'MEDIUM', 'HIGH', 'URGENT'] as const
export type Priority = (typeof PRIORITIES)[number]

export interface Task {
  id: UUID
  project_id: UUID
  key: string
  number: number
  title: string
  description: string
  status: TaskStatus
  priority: Priority
  position: number
  flags: string[]
  assignee_id: UUID | null
  reporter_id: UUID | null
  blocked_by: UUID[]
  estimated_hours: number | null
  actual_hours: number | null
  due_date: string | null
  version: number
  created_at: string
  updated_at: string
}

export type JobStatus = 'queued' | 'running' | 'awaiting_review' | 'approved' | 'rejected' | 'failed' | 'cancelled'
export const OPEN_JOB_STATUSES: readonly JobStatus[] = ['queued', 'running', 'awaiting_review']

export interface Job {
  id: UUID
  project_id: UUID
  task_id: UUID
  agent_id: UUID
  requested_by: UUID
  rules: string
  status: JobStatus
  result: string | null
  review_note: string | null
  attempts: number
  max_attempts: number
  lease_expires_at: string | null
  created_at: string
  updated_at: string
}

export interface Comment {
  id: UUID
  task_id: UUID
  author_id: UUID
  author_name?: string
  author_kind?: UserKind
  content: string
  created_at: string
  updated_at: string
}

export interface AuthResponse {
  token: string
  expires_at: string
  user: User
}
export interface MeResponse {
  user: User
  workspaces: Workspace[]
}
export interface BoardColumn {
  status: TaskStatus
  tasks: Task[]
}
export interface Board {
  project: Project
  columns: BoardColumn[]
}
export interface GraphNode {
  id: UUID
  key: string
  title: string
  status: TaskStatus
  level: number
}
export interface GraphEdge {
  blocker_id: UUID
  blocked_id: UUID
}
export interface Graph {
  nodes: GraphNode[]
  edges: GraphEdge[]
  ready: UUID[]
}
export interface AgentKeyResponse {
  agent: User
  api_key: string
  note: string
}
export type ReviewDecision = 'approve' | 'reject' | 'request_changes'

export interface RegisterInput {
  email: string
  password: string
  full_name: string
}
export interface LoginInput {
  email: string
  password: string
}
export interface CreateProjectInput {
  key: string
  name: string
  description: string
}
export interface CreateTaskInput {
  title: string
  description?: string
  priority?: Priority
  flags?: string[]
  blocked_by?: UUID[]
}
export interface UpdateTaskInput {
  version: number
  title?: string
  description?: string
  status?: TaskStatus
  priority?: Priority
  position?: number
  flags?: string[]
}
export interface CreateJobInput {
  agent_id: UUID
  rules: string
  max_attempts?: number
}

export interface LinkedIdentity {
  provider: 'google' | 'github'
  email: string
  linked_at: string
}
export interface ProfileWorkspace {
  slug: string
  name: string
  kind: WorkspaceKind
  role: Role
  assigned: Partial<Record<TaskStatus, number>>
}
export interface Profile {
  user: User
  has_password: boolean
  identities: LinkedIdentity[]
  active_sessions: number
  workspaces: ProfileWorkspace[]
}
