import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ApiError } from '../../api/errors'
import type { Job } from '../../api/types'
import { ShortcutListener } from '../shortcuts/ShortcutListener'
import { ReviewsPage } from './ReviewsPage'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('../../api/projects', () => ({ listProjects: vi.fn() }))
vi.mock('../../api/jobs', () => ({ listJobs: vi.fn(), reviewJob: vi.fn() }))
vi.mock('../../api/tasks', () => ({ getTask: vi.fn() }))
vi.mock('../../api/workspaces', () => ({ listMembers: vi.fn() }))

import { listJobs, reviewJob } from '../../api/jobs'
import { listProjects } from '../../api/projects'
import { getTask } from '../../api/tasks'
import { listMembers } from '../../api/workspaces'

const job = {
  id: 'j1', project_id: 'p1', task_id: 't1', agent_id: 'a1', rules: 'be nice', result: 'done',
  attempts: 1, max_attempts: 3, updated_at: '2026-12-08T09:00:00Z',
} as Job

function setup() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const spy = vi.spyOn(qc, 'invalidateQueries')
  render(
    <QueryClientProvider client={qc}>
      <ReviewsPage slug="w" />
      <ShortcutListener />
    </QueryClientProvider>,
  )
  return { spy }
}

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(listProjects).mockResolvedValue([{ id: 'p1', name: 'P' }] as never)
  vi.mocked(getTask).mockResolvedValue({ id: 't1', key: 'API-1', title: 'Do it' } as never)
  vi.mocked(listMembers).mockResolvedValue([] as never)
  vi.mocked(listJobs).mockResolvedValue([job])
})

describe('ReviewsPage', () => {
  it('does not review the same job twice while the list is stale', async () => {
    vi.mocked(reviewJob).mockResolvedValue(job)
    setup()
    await screen.findByText('Do it', { selector: 'h2' })
    fireEvent.keyDown(document.body, { key: 'a' })
    await waitFor(() => expect(reviewJob).toHaveBeenCalledTimes(1))
    await screen.findByText('Nothing to review')
    fireEvent.keyDown(document.body, { key: 'a' })
    expect(reviewJob).toHaveBeenCalledTimes(1)
  })

  it('handles a 409 with a refresh and a clear toast', async () => {
    vi.mocked(reviewJob).mockRejectedValue(new ApiError(409, 'conflict', 'conflict'))
    const { spy } = setup()
    await screen.findByText('Do it', { selector: 'h2' })
    fireEvent.keyDown(document.body, { key: 'a' })
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith('This job was already reviewed. The list has been refreshed.'),
    )
    expect(spy).toHaveBeenCalledWith({ queryKey: ['jobs'] })
  })

  it('shows an alert when a jobs query fails', async () => {
    vi.mocked(listJobs).mockRejectedValue(new ApiError(500, 'internal', 'boom'))
    setup()
    const alert = await screen.findByRole('alert')
    expect(alert.textContent).toBe('Some projects failed to load. Reload the page to try again.')
    expect(screen.queryByText('Nothing to review')).toBeNull()
  })
})
