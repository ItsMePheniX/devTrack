import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { registerShortcut } from '../shortcuts/registry'
import { CommandPalette } from './CommandPalette'

const offs: Array<() => void> = []
afterEach(() => offs.splice(0).forEach((off) => off()))

describe('CommandPalette', () => {
  it('lists registered actions and go-to items, and runs the chosen one', async () => {
    const create = vi.fn()
    const hidden = vi.fn()
    const goBoard = vi.fn()
    offs.push(registerShortcut({ id: 'board.new', keys: 'c', label: 'Create task', group: 'Board', run: create }))
    offs.push(registerShortcut({ id: 'board.down', keys: 'j', label: 'Next card', group: 'Board', palette: false, run: hidden }))
    const onOpenChange = vi.fn()

    render(<CommandPalette open onOpenChange={onOpenChange} goTo={[{ id: 'go.api', label: 'API: board', run: goBoard }]} />)

    expect(screen.getByText('Create task')).toBeTruthy()
    expect(screen.getByText('API: board')).toBeTruthy()
    expect(screen.queryByText('Next card')).toBeNull()

    fireEvent.click(screen.getByText('Create task'))
    expect(onOpenChange).toHaveBeenCalledWith(false)
    await waitFor(() => expect(create).toHaveBeenCalledOnce())
  })

  it('puts Navigation items under Go to and hides palette:false items', () => {
    offs.push(registerShortcut({ id: 'nav.x', keys: 'g x', label: 'Go to x', group: 'Navigation', run: vi.fn() }))
    offs.push(registerShortcut({ id: 'toggle', keys: 'mod+k', label: 'Toggle palette', group: 'General', palette: false, run: vi.fn() }))
    render(<CommandPalette open onOpenChange={vi.fn()} goTo={[]} />)
    const goGroup = screen.getByText('Go to', { selector: '[cmdk-group-heading]' }).closest('[cmdk-group]') as HTMLElement
    expect(goGroup.textContent).toContain('Go to x')
    expect(screen.queryByText('Toggle palette')).toBeNull()
  })

  it('lists extra actions (no shortcut) under Actions and runs them', async () => {
    const logOut = vi.fn()
    render(<CommandPalette open onOpenChange={vi.fn()} goTo={[]} extraActions={[{ id: 'logout', label: 'Log out', run: logOut }]} />)
    const actions = screen.getByText('Actions', { selector: '[cmdk-group-heading]' }).closest('[cmdk-group]') as HTMLElement
    expect(actions.textContent).toContain('Log out')
    fireEvent.click(screen.getByText('Log out'))
    await waitFor(() => expect(logOut).toHaveBeenCalledOnce())
  })

  it('runs the action after closing, not synchronously', async () => {
    const run = vi.fn()
    const order: string[] = []
    offs.push(registerShortcut({ id: 'a', keys: 'c', label: 'Do it', group: 'Board', run: () => { order.push('run'); run() } }))
    render(<CommandPalette open onOpenChange={() => order.push('close')} goTo={[]} />)
    fireEvent.click(screen.getByText('Do it'))
    expect(run).not.toHaveBeenCalled()
    await waitFor(() => expect(run).toHaveBeenCalledOnce())
    expect(order).toEqual(['close', 'run'])
  })

  it('projects mode shows only goTo items', () => {
    offs.push(registerShortcut({ id: 'a', keys: 'c', label: 'Do it', group: 'Board', run: vi.fn() }))
    render(<CommandPalette open mode="projects" onOpenChange={vi.fn()} goTo={[{ id: 'p', label: 'API: board', run: vi.fn() }]} />)
    expect(screen.getByText('API: board')).toBeTruthy()
    expect(screen.queryByText('Do it')).toBeNull()
    expect(screen.getByPlaceholderText('Switch project…')).toBeTruthy()
  })

  it('does not swallow Ctrl+K inside the input', () => {
    render(<CommandPalette open onOpenChange={vi.fn()} goTo={[]} />)
    const input = screen.getByPlaceholderText('Type a command or search')
    const ev = new KeyboardEvent('keydown', { key: 'k', ctrlKey: true, bubbles: true, cancelable: true })
    input.dispatchEvent(ev)
    expect(ev.defaultPrevented).toBe(false)
  })
})
