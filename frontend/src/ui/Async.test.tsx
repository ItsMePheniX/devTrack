import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import type { UseQueryResult } from '@tanstack/react-query'
import { ApiError } from '../api/errors'
import { Async } from './Async'

function failed(error: unknown, refetch = vi.fn()) {
  return { isPending: false, isError: true, error, refetch } as unknown as UseQueryResult<string>
}

describe('Async errors', () => {
  it('offers Try again for a network failure and refetches', () => {
    const refetch = vi.fn().mockResolvedValue(undefined)
    render(<Async query={failed(new ApiError(0, 'network_error', 'offline'), refetch)}>{(d) => d}</Async>)
    expect(screen.getByText("Couldn't reach the server. Check your connection and try again.")).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Try again' }))
    expect(refetch).toHaveBeenCalledOnce()
  })

  it('does not offer Try again for other errors', () => {
    render(<Async query={failed(new ApiError(500, 'internal', 'boom'))}>{(d) => d}</Async>)
    expect(screen.getByRole('alert')).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Try again' })).toBeNull()
  })
})
