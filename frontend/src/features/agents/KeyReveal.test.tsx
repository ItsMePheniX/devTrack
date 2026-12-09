import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { KeyReveal } from './KeyReveal'

const FALLBACK = "Couldn't copy. Select the key and copy it yourself."
const setClipboard = (value: unknown) => Object.defineProperty(navigator, 'clipboard', { value, configurable: true })
const mount = () => render(<KeyReveal name="bot" apiKey="k-123" note="shown once" onDone={() => {}} />)

describe('KeyReveal copy', () => {
  afterEach(() => setClipboard(undefined))

  it('shows Copied after a successful copy', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    setClipboard({ writeText })
    mount()
    fireEvent.click(screen.getByRole('button', { name: 'Copy key' }))
    await waitFor(() => expect(screen.getByRole('button', { name: 'Copied' })).toBeTruthy())
    expect(writeText).toHaveBeenCalledWith('k-123')
  })

  it('shows the fallback when the clipboard is unavailable', () => {
    setClipboard(undefined)
    mount()
    fireEvent.click(screen.getByRole('button', { name: 'Copy key' }))
    expect(screen.getByText(FALLBACK)).toBeTruthy()
  })

  it('shows the fallback when writeText rejects', async () => {
    setClipboard({ writeText: vi.fn().mockRejectedValue(new Error('denied')) })
    mount()
    fireEvent.click(screen.getByRole('button', { name: 'Copy key' }))
    await waitFor(() => expect(screen.getByText(FALLBACK)).toBeTruthy())
  })
})
