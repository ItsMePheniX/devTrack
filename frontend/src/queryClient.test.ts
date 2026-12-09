import { beforeEach, describe, expect, it, vi } from 'vitest'
import { toast } from 'sonner'
import { ApiError } from './api/errors'
import { createQueryClient } from './queryClient'

vi.mock('sonner', () => ({ toast: { error: vi.fn(), success: vi.fn() } }))

beforeEach(() => vi.mocked(toast.error).mockReset())

function run(qc: ReturnType<typeof createQueryClient>, fn: (v: { n: number }) => Promise<unknown>, silent = false) {
  const mutation = qc.getMutationCache().build(qc, { mutationFn: fn, meta: { silent } })
  return mutation.execute({ n: 1 }).catch(() => undefined)
}

describe('mutation error toasts', () => {
  it('offers a Retry action for a network failure that re-runs the mutation with the same variables', async () => {
    const qc = createQueryClient()
    const fn = vi.fn()
      .mockRejectedValueOnce(new ApiError(0, 'network_error', 'offline'))
      .mockResolvedValueOnce('ok')
    await run(qc, fn)

    expect(toast.error).toHaveBeenCalledWith(
      "Couldn't reach the server. Check your connection and try again.",
      { action: { label: 'Retry', onClick: expect.any(Function) } },
    )
    const opts = vi.mocked(toast.error).mock.calls[0][1] as unknown as { action: { onClick: () => void } }
    opts.action.onClick()
    await vi.waitFor(() => expect(fn).toHaveBeenCalledTimes(2))
    expect(fn.mock.calls[1][0]).toEqual({ n: 1 })
    expect(toast.error).toHaveBeenCalledOnce()
  })

  it('shows a plain toast for other errors', async () => {
    const qc = createQueryClient()
    await run(qc, () => Promise.reject(new ApiError(500, 'internal', 'boom')))
    expect(toast.error).toHaveBeenCalledWith('Something went wrong on the server. Try again.')
  })

  it('stays quiet for silent mutations', async () => {
    const qc = createQueryClient()
    await run(qc, () => Promise.reject(new ApiError(0, 'network_error', 'offline')), true)
    expect(toast.error).not.toHaveBeenCalled()
  })
})
