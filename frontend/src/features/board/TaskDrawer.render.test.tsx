import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ApiError } from '../../api/errors'
import { qk } from '../../api/keys'
import * as tasksApi from '../../api/tasks'
import { task } from '../../test/factories'
import { ShortcutListener } from '../shortcuts/ShortcutListener'
import { TaskDrawer } from './TaskDrawer'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))
vi.mock('../../api/tasks')
vi.mock('../../api/comments', () => ({ listComments: vi.fn().mockResolvedValue([]), createComment: vi.fn() }))

function setup(t = task({ project_id: 'p', version: 1 }), onClose = vi.fn()) {
  vi.mocked(tasksApi.getTask).mockResolvedValue(t)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <TaskDrawer taskId={t.id} projectId="p" tasks={[t]} onClose={onClose} />
      <ShortcutListener />
    </QueryClientProvider>,
  )
  return { qc, t, onClose }
}

beforeEach(() => {
  vi.mocked(toast.error).mockReset()
  vi.mocked(tasksApi.updateTask).mockReset()
})
afterEach(() => {
  vi.restoreAllMocks()
})

describe('TaskDrawer', () => {
  it('shows a 422 field error under Title', async () => {
    setup()
    vi.mocked(tasksApi.updateTask).mockRejectedValue(new ApiError(422, 'validation', 'invalid', { title: 'title is too long' }))
    const input = await screen.findByLabelText('Title')
    fireEvent.change(input, { target: { value: 'x' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    expect(await screen.findByText('title is too long')).toBeTruthy()
  })

  it('keeps typed values and toasts on a 409', async () => {
    setup()
    vi.mocked(tasksApi.updateTask).mockRejectedValue(new ApiError(409, 'conflict', 'version conflict'))
    const input = (await screen.findByLabelText('Title')) as HTMLInputElement
    fireEvent.change(input, { target: { value: 'My edit' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() =>
      expect(toast.error).toHaveBeenCalledWith(
        'This task was changed by someone else. Your edits are kept; save again to overwrite them.',
      ),
    )
    expect(input.value).toBe('My edit')
  })

  it('does not reset the typed title when a refetch brings a newer version', async () => {
    const { qc, t } = setup()
    const input = (await screen.findByLabelText('Title')) as HTMLInputElement
    fireEvent.change(input, { target: { value: 'Half typed' } })
    qc.setQueryData(qk.task(t.id), { ...t, version: 2, title: 'Server title' })
    await waitFor(() => expect(qc.getQueryData<typeof t>(qk.task(t.id))?.version).toBe(2))
    expect((screen.getByLabelText('Title') as HTMLInputElement).value).toBe('Half typed')
  })

  it('shows not-found for a task of another project', async () => {
    setup(task({ project_id: 'other' }))
    expect(await screen.findByText(/doesn't exist/)).toBeTruthy()
    expect(screen.queryByLabelText('Title')).toBeNull()
  })

  it('saves only the edited field after a refetch changed another one, and shows the new server value', async () => {
    const { qc, t } = setup(task({ project_id: 'p', version: 1, title: 'Old title', description: 'Old desc' }))
    const title = (await screen.findByLabelText('Title')) as HTMLInputElement
    fireEvent.change(title, { target: { value: 'My title' } })
    act(() => {
      qc.setQueryData(qk.task(t.id), { ...t, version: 2, description: 'Their desc' })
    })
    await waitFor(() => expect((screen.getByLabelText('Description') as HTMLTextAreaElement).value).toBe('Their desc'))
    expect(title.value).toBe('My title')

    vi.mocked(tasksApi.updateTask).mockResolvedValue({ ...t, version: 3, title: 'My title', description: 'Their desc' })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(tasksApi.updateTask).toHaveBeenCalled())
    expect(tasksApi.updateTask).toHaveBeenCalledWith(t.id, { version: 2, title: 'My title' })
  })

  it('keeps text typed while a save is in flight', async () => {
    const { t } = setup(task({ project_id: 'p', version: 1, title: 'Old' }))
    let resolve!: (v: typeof t) => void
    vi.mocked(tasksApi.updateTask).mockReturnValue(new Promise((r) => (resolve = r)))
    const title = (await screen.findByLabelText('Title')) as HTMLInputElement
    fireEvent.change(title, { target: { value: 'New' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save changes' }))
    await waitFor(() => expect(tasksApi.updateTask).toHaveBeenCalled())
    fireEvent.change(title, { target: { value: 'New and more' } })
    await act(async () => resolve({ ...t, version: 2, title: 'New' }))
    expect(title.value).toBe('New and more')
    expect((screen.getByRole('button', { name: 'Save changes' }) as HTMLButtonElement).disabled).toBe(false)
  })

  it('does not send a save when nothing differs from the server', async () => {
    setup()
    const title = (await screen.findByLabelText('Title')) as HTMLInputElement
    fireEvent.submit(title.closest('form')!)
    await new Promise((r) => setTimeout(r, 10))
    expect(tasksApi.updateTask).not.toHaveBeenCalled()
  })
})

describe('TaskDrawer close with unsaved edits', () => {
  async function dirtySetup() {
    const s = setup(task({ project_id: 'p', key: 'API-7' }))
    const title = (await screen.findByLabelText('Title')) as HTMLInputElement
    fireEvent.change(title, { target: { value: 'Unsaved' } })
    return s
  }

  it('closes without asking when nothing is unsaved', async () => {
    const confirm = vi.spyOn(window, 'confirm')
    const { onClose } = setup()
    await screen.findByLabelText('Title')
    fireEvent.click(screen.getByRole('button', { name: 'Close task' }))
    expect(confirm).not.toHaveBeenCalled()
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('asks before Close discards edits, and closes when confirmed', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const { onClose } = await dirtySetup()
    fireEvent.click(screen.getByRole('button', { name: 'Close task' }))
    expect(confirm).toHaveBeenCalledWith('Discard your unsaved changes to API-7?')
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('stays open when Close is not confirmed', async () => {
    vi.spyOn(window, 'confirm').mockReturnValue(false)
    const { onClose } = await dirtySetup()
    fireEvent.click(screen.getByRole('button', { name: 'Close task' }))
    expect(onClose).not.toHaveBeenCalled()
    expect((screen.getByLabelText('Title') as HTMLInputElement).value).toBe('Unsaved')
  })

  it('asks before Escape discards edits, and closes when confirmed', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(true)
    const { onClose } = await dirtySetup()
    fireEvent.keyDown(document.body, { key: 'Escape' })
    expect(confirm).toHaveBeenCalledWith('Discard your unsaved changes to API-7?')
    expect(onClose).toHaveBeenCalledOnce()
  })

  it('stays open when Escape is not confirmed', async () => {
    const confirm = vi.spyOn(window, 'confirm').mockReturnValue(false)
    const { onClose } = await dirtySetup()
    fireEvent.keyDown(document.body, { key: 'Escape' })
    expect(confirm).toHaveBeenCalledOnce()
    expect(onClose).not.toHaveBeenCalled()
  })
})
