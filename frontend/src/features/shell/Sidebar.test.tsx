import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { createMemoryHistory, createRootRoute, createRouter, RouterProvider } from '@tanstack/react-router'
import type { Workspace } from '../../api/types'
import { workspaceGoTo } from './AppShell'
import { Sidebar } from './Sidebar'

const ws = (slug: string, name: string, kind: Workspace['kind']): Workspace =>
  ({ id: slug, slug, name, kind, owner_id: 'u', created_at: '' })
const workspaces = [ws('me', 'My space', 'personal'), ws('acme', 'Acme', 'team')]

describe('workspaceGoTo', () => {
  it('lists every workspace except the current one', () => {
    const go = vi.fn()
    const items = workspaceGoTo(workspaces, 'me', go)
    expect(items.map((i) => i.label)).toEqual(['Workspace: Acme'])
    items[0].run()
    expect(go).toHaveBeenCalledWith('acme')
  })
})

describe('Sidebar workspaces', () => {
  it('links each workspace and marks the current one', async () => {
    const rootRoute = createRootRoute({
      component: () => <Sidebar nav={[]} slug="me" projects={[]} workspaces={workspaces} />,
    })
    const router = createRouter({ routeTree: rootRoute, history: createMemoryHistory({ initialEntries: ['/'] }) })
    render(<RouterProvider router={router} />)

    const acme = await screen.findByRole('link', { name: /Acme/ })
    expect(acme.getAttribute('href')).toBe('/w/acme')
    expect(acme.getAttribute('aria-current')).toBeNull()
    const mine = screen.getByRole('link', { name: /My space/ })
    expect(mine.getAttribute('aria-current')).toBe('true')
    expect(screen.getByText('Workspaces')).toBeTruthy()
  })
})
