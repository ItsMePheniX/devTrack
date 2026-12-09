import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { Modal } from './Modal'

describe('Modal', () => {
  it('renders children only while open', () => {
    const { rerender } = render(
      <Modal open={false} onClose={() => {}} title="New task">
        <p>body</p>
      </Modal>,
    )
    expect(screen.queryByText('body')).toBeNull()
    rerender(
      <Modal open onClose={() => {}} title="New task">
        <p>body</p>
      </Modal>,
    )
    expect(screen.getByText('body')).toBeTruthy()
    expect(screen.getByRole('dialog', { name: 'New task' })).toBeTruthy()
  })

  it('calls onClose on Escape', () => {
    const onClose = vi.fn()
    render(
      <Modal open onClose={onClose} title="New task">
        <p>body</p>
      </Modal>,
    )
    fireEvent.keyDown(screen.getByText('body'), { key: 'Escape' })
    expect(onClose).toHaveBeenCalled()
  })
})
