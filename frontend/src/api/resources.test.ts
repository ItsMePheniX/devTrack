import { beforeEach, describe, expect, it, vi } from 'vitest'
import { login, me, register } from './auth'
import { createAgent, getWorkspace, listMembers, rotateAgentKey } from './workspaces'
import { createProject, getBoard, getGraph, listProjects } from './projects'
import { addDependency, createTask, deleteTask, getTask, removeDependency, updateTask } from './tasks'
import { createComment, listComments } from './comments'
import { createJob, listJobs, reviewJob } from './jobs'

const fetchMock = vi.fn()
beforeEach(() => {
  fetchMock.mockReset()
  fetchMock.mockImplementation(async () => new Response('{}', { status: 200 }))
  vi.stubGlobal('fetch', fetchMock)
})

type Case = [name: string, call: () => Promise<unknown>, method: string, path: string, body?: unknown, idemKey?: string]

const cases: Case[] = [
  ['register', () => register({ email: 'a@b.c', password: 'pw', full_name: 'A' }), 'POST', '/auth/register', { email: 'a@b.c', password: 'pw', full_name: 'A' }],
  ['login', () => login({ email: 'a@b.c', password: 'pw' }), 'POST', '/auth/login', { email: 'a@b.c', password: 'pw' }],
  ['me', () => me(), 'GET', '/me'],
  ['getWorkspace', () => getWorkspace('acme'), 'GET', '/workspaces/acme'],
  ['listMembers', () => listMembers('acme'), 'GET', '/workspaces/acme/members'],
  ['createAgent', () => createAgent('acme', 'bot', 'k1'), 'POST', '/workspaces/acme/agents', { name: 'bot' }, 'k1'],
  ['rotateAgentKey', () => rotateAgentKey('acme', 'ag1'), 'POST', '/workspaces/acme/agents/ag1/rotate-key'],
  ['listProjects', () => listProjects('acme'), 'GET', '/workspaces/acme/projects'],
  ['createProject', () => createProject('acme', { key: 'API', name: 'Api', description: '' }, 'k2'), 'POST', '/workspaces/acme/projects', { key: 'API', name: 'Api', description: '' }, 'k2'],
  ['getBoard', () => getBoard('p1'), 'GET', '/projects/p1/board'],
  ['getGraph', () => getGraph('p1'), 'GET', '/projects/p1/graph'],
  ['createTask', () => createTask('p1', { title: 'T' }, 'k3'), 'POST', '/projects/p1/tasks', { title: 'T' }, 'k3'],
  ['getTask', () => getTask('t1'), 'GET', '/tasks/t1'],
  ['updateTask', () => updateTask('t1', { version: 2, status: 'DONE' }), 'PATCH', '/tasks/t1', { version: 2, status: 'DONE' }],
  ['deleteTask', () => deleteTask('t1'), 'DELETE', '/tasks/t1'],
  ['addDependency', () => addDependency('t1', 't0'), 'POST', '/tasks/t1/dependencies', { blocker_id: 't0' }],
  ['removeDependency', () => removeDependency('t1', 't0'), 'DELETE', '/tasks/t1/dependencies/t0'],
  ['listComments', () => listComments('t1'), 'GET', '/tasks/t1/comments'],
  ['createComment', () => createComment('t1', 'hi', 'k4'), 'POST', '/tasks/t1/comments', { content: 'hi' }, 'k4'],
  ['listJobs', () => listJobs('p1'), 'GET', '/projects/p1/agent-jobs'],
  ['listJobs filtered', () => listJobs('p1', 'awaiting_review'), 'GET', '/projects/p1/agent-jobs?status=awaiting_review'],
  ['createJob', () => createJob('t1', { agent_id: 'ag1', rules: 'r', max_attempts: 2 }, 'k5'), 'POST', '/tasks/t1/agent-jobs', { agent_id: 'ag1', rules: 'r', max_attempts: 2 }, 'k5'],
  ['reviewJob', () => reviewJob('j1', 'approve', 'ok'), 'POST', '/agent-jobs/j1/review', { decision: 'approve', note: 'ok' }],
]

describe('resource modules', () => {
  it.each(cases)('%s', async (_name, call, method, path, body, idemKey) => {
    await call()
    const [url, init] = fetchMock.mock.calls[0]
    expect(url.endsWith('/api/v1' + path)).toBe(true)
    expect(init.method).toBe(method)
    expect(init.body === undefined ? undefined : JSON.parse(init.body)).toEqual(body)
    expect(init.headers['Idempotency-Key']).toBe(idemKey)
  })

  it('encodes path segments', async () => {
    await getWorkspace('a/b')
    expect(fetchMock.mock.calls[0][0].endsWith('/workspaces/a%2Fb')).toBe(true)
  })
})
