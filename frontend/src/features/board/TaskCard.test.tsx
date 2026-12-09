import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { DragDropProvider } from '@dnd-kit/react'
import type { Task } from '../../api/types'
import { TaskCard } from './TaskCard'

const task = {
  id: 't1', key: 'DT-1', title: 'Write tests', priority: 'MEDIUM', status: 'TODO',
  flags: [], blocked_by: [], position: 1, version: 1,
} as unknown as Task

function setup() {
  const onOpen = vi.fn()
  const onFocus = vi.fn()
  const { container } = render(
    <DragDropProvider>
      <ul>
        <TaskCard task={task} index={0} tag={null} focused={false} onOpen={onOpen} onFocus={onFocus} />
      </ul>
    </DragDropProvider>,
  )
  return { onOpen, onFocus, li: container.querySelector('li')! }
}

describe('TaskCard', () => {
  it('keeps the button as the only tab stop', () => {
    const { li } = setup()
    expect(li.getAttribute('tabindex')).not.toBe('0')
    expect(li.getAttribute('role')).not.toBe('button')
  })

  it('opens on click', () => {
    const { onOpen } = setup()
    fireEvent.click(screen.getByRole('button', { name: 'DT-1 Write tests' }))
    expect(onOpen).toHaveBeenCalledWith('t1')
  })

  it('reports focus', () => {
    const { onFocus } = setup()
    screen.getByRole('button', { name: 'DT-1 Write tests' }).focus()
    expect(onFocus).toHaveBeenCalledWith('t1')
  })
})
