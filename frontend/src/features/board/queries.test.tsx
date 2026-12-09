import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { ReactNode } from 'react'
import { act, renderHook, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { qk } from '../../api/keys'
import type { Board, Job } from '../../api/types'
import { task } from '../../test/factories'
import { jobsRefetchInterval, useMoveTask } from './queries'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

const fetchMock = vi.fn()
beforeEach(() => {
  fetchMock.mockReset()
  vi.mocked(toast.error).mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

function setup() {
  const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
  const a = task({ id: 'a', key: 'API-1', version: 3 })
  const board: Board = {
    project: {} as Board['project'],
    columns: [
      { status: 'TODO', tasks: [a] },
      { status: 'IN_PROGRESS', tasks: [] },
      { status: 'IN_REVIEW', tasks: [] },
      { status: 'DONE', tasks: [] },
    ],
  }
  qc.setQueryData(qk.board('p'), board)
  const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
  const { result } = renderHook(() => useMoveTask('p'), { wrapper })
  return { qc, a, board, result }
}

describe('useMoveTask', () => {
  it('sends status, position and version, then stores the returned task', async () => {
    const { qc, a, result } = setup()
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ ...a, status: 'IN_PROGRESS', version: 4 }), { status: 200 }))

    act(() => result.current.move(a, 'IN_PROGRESS', 0))

    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toEqual({ version: 3, status: 'IN_PROGRESS', position: 1024 })
    await waitFor(() => {
      const board = qc.getQueryData<Board>(qk.board('p'))!
      expect(board.columns[1].tasks[0]).toMatchObject({ id: 'a', version: 4 })
    })
  })

  it('rolls back and explains a version conflict', async () => {
    const { qc, a, board, result } = setup()
    fetchMock.mockResolvedValue(
      new Response(JSON.stringify({ error: { code: 'version_conflict', message: 'the task was changed by someone else' } }), { status: 409 }),
    )

    act(() => result.current.move(a, 'DONE', 0))

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('API-1 was changed by someone else. The board has been reloaded.'))
    expect(qc.getQueryData(qk.board('p'))).toEqual(board)
  })

  it('explains a blocked move', async () => {
    const { a, result } = setup()
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ error: { code: 'task_blocked', message: 'x' } }), { status: 409 }))
    act(() => result.current.move(a, 'IN_PROGRESS', 0))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith("API-1 has blockers that aren't done yet."))
  })
})

describe('useMoveTask optimistic flow', () => {
  it('shows the move before the response and invalidates board and graph after', async () => {
    const { qc, a, result } = setup()
    const spy = vi.spyOn(qc, 'invalidateQueries')
    let resolve!: (r: Response) => void
    fetchMock.mockReturnValue(new Promise<Response>((r) => (resolve = r)))

    act(() => result.current.move(a, 'IN_PROGRESS', 0))

    await waitFor(() => expect(qc.getQueryData<Board>(qk.board('p'))!.columns[1].tasks.map((t) => t.id)).toEqual(['a']))
    expect(qc.getQueryData<Board>(qk.board('p'))!.columns[0].tasks).toEqual([])
    expect(spy).not.toHaveBeenCalled()

    resolve(new Response(JSON.stringify({ ...a, status: 'IN_PROGRESS', version: 4 }), { status: 200 }))
    await waitFor(() => expect(spy).toHaveBeenCalledWith({ queryKey: qk.board('p') }))
    expect(spy).toHaveBeenCalledWith({ queryKey: qk.graph('p') })
  })

  it('refetches the board on a 409', async () => {
    const { qc, a, result } = setup()
    const spy = vi.spyOn(qc, 'invalidateQueries')
    fetchMock.mockResolvedValue(new Response(JSON.stringify({ error: { code: 'version_conflict', message: 'x' } }), { status: 409 }))
    act(() => result.current.move(a, 'DONE', 0))
    await waitFor(() => expect(spy).toHaveBeenCalledWith({ queryKey: qk.board('p') }))
  })

  it('keeps a second in-flight move when the first one fails', async () => {
    const qc = new QueryClient({ defaultOptions: { mutations: { retry: false } } })
    const a = task({ id: 'a', key: 'API-1', position: 1024 })
    const b = task({ id: 'b', key: 'API-2', position: 2048 })
    qc.setQueryData<Board>(qk.board('p'), {
      project: {} as Board['project'],
      columns: [
        { status: 'TODO', tasks: [a, b] },
        { status: 'IN_PROGRESS', tasks: [] },
        { status: 'IN_REVIEW', tasks: [] },
        { status: 'DONE', tasks: [] },
      ],
    })
    const wrapper = ({ children }: { children: ReactNode }) => <QueryClientProvider client={qc}>{children}</QueryClientProvider>
    const { result } = renderHook(() => useMoveTask('p'), { wrapper })
    const spy = vi.spyOn(qc, 'invalidateQueries')
    let resolveB!: (r: Response) => void
    fetchMock
      .mockResolvedValueOnce(new Response(JSON.stringify({ error: { code: 'version_conflict', message: 'x' } }), { status: 409 }))
      .mockReturnValueOnce(new Promise<Response>((r) => (resolveB = r)))

    act(() => result.current.move(a, 'IN_PROGRESS', 0))
    act(() => result.current.move(b, 'DONE', 0))

    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('API-1 was changed by someone else. The board has been reloaded.'))
    const board = qc.getQueryData<Board>(qk.board('p'))!
    expect(board.columns[0].tasks.map((t) => t.id)).toEqual(['a'])
    expect(board.columns[3].tasks.map((t) => t.id)).toEqual(['b'])
    // B is still in flight, so only the 409 refetch has happened, not the settle invalidation of graph.
    expect(spy).not.toHaveBeenCalledWith({ queryKey: qk.graph('p') })
    resolveB(new Response(JSON.stringify({ ...b, status: 'DONE', version: 2 }), { status: 200 }))
    await waitFor(() => expect(spy).toHaveBeenCalledWith({ queryKey: qk.graph('p') }))
  })
})

describe('useMoveTask serialization', () => {
  it('chains a second move of the same task after the first and sends the version it returned', async () => {
    const { qc, a, result } = setup()
    let resolveFirst!: (r: Response) => void
    fetchMock
      .mockReturnValueOnce(new Promise<Response>((r) => (resolveFirst = r)))
      .mockResolvedValueOnce(new Response(JSON.stringify({ ...a, status: 'IN_REVIEW', version: 5 }), { status: 200 }))

    act(() => result.current.move(a, 'IN_PROGRESS', 0))
    act(() => result.current.move(a, 'IN_REVIEW', 0))

    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(1))
    // The second PATCH waits for the first.
    await new Promise((r) => setTimeout(r, 20))
    expect(fetchMock).toHaveBeenCalledTimes(1)

    resolveFirst(new Response(JSON.stringify({ ...a, status: 'IN_PROGRESS', version: 4 }), { status: 200 }))
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
    expect(JSON.parse(fetchMock.mock.calls[0][1].body)).toMatchObject({ version: 3, status: 'IN_PROGRESS' })
    expect(JSON.parse(fetchMock.mock.calls[1][1].body)).toMatchObject({ version: 4, status: 'IN_REVIEW' })
    await waitFor(() => {
      const board = qc.getQueryData<Board>(qk.board('p'))!
      expect(board.columns[2].tasks[0]).toMatchObject({ id: 'a', version: 5 })
    })
    expect(toast.error).not.toHaveBeenCalled()
  })
})

describe('jobsRefetchInterval', () => {
  const j = (status: Job['status']) => ({ status }) as Job
  it('polls only while a job is queued or running', () => {
    expect(jobsRefetchInterval(undefined)).toBe(false)
    expect(jobsRefetchInterval([j('approved'), j('awaiting_review')])).toBe(false)
    expect(jobsRefetchInterval([j('queued')])).toBe(5000)
    expect(jobsRefetchInterval([j('running')])).toBe(5000)
  })
})
