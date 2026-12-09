import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor, within } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter } from '@tanstack/react-router'
import type { Profile } from '@/api/types'
import { ProfilePage } from './ProfilePage'

const fetchMock = vi.fn()
beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})

const base: Profile = {
  user: { id: 'u1', kind: 'human', email: 'ada@example.test', full_name: 'Ada Lovelace', created_at: '2026-01-02T00:00:00Z' },
  has_password: true,
  identities: [{ provider: 'github', email: 'ada@gh.test', linked_at: '2026-02-03T00:00:00Z' }],
  active_sessions: 2,
  workspaces: [{ slug: 'ada-1', name: "Ada's workspace", kind: 'personal', role: 'owner', assigned: { TODO: 3, DONE: 1 } }],
}

// Answers by URL; anything else fails the test loudly.
function serve(profile: Profile, extra: Record<string, (init: RequestInit) => Response> = {}) {
  fetchMock.mockImplementation((url: string, init: RequestInit = {}) => {
    const path = url.replace(/^.*\/api\/v1/, '')
    const key = `${init.method ?? 'GET'} ${path}`
    if (extra[key]) return Promise.resolve(extra[key](init))
    if (key === 'GET /me/profile') return Promise.resolve(new Response(JSON.stringify(profile)))
    if (key === 'GET /auth/providers') return Promise.resolve(new Response(JSON.stringify({ providers: ['github', 'google'] })))
    return Promise.reject(new Error(`unexpected ${key}`))
  })
}

function renderPage() {
  const root = createRootRoute()
  const page = createRoute({ getParentRoute: () => root, path: '/profile', component: () => <ProfilePage /> })
  const ws = createRoute({ getParentRoute: () => root, path: '/w/$slug', component: () => null })
  const login = createRoute({ getParentRoute: () => root, path: '/login', component: () => null })
  const router = createRouter({
    routeTree: root.addChildren([page, ws, login]),
    history: createMemoryHistory({ initialEntries: ['/profile'] }),
  })
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(<QueryClientProvider client={qc}><RouterProvider router={router} /></QueryClientProvider>)
}

describe('ProfilePage', () => {
  it('shows the user, linked logins, assigned work and sessions', async () => {
    serve(base)
    renderPage()
    expect(await screen.findByRole('heading', { name: 'Ada Lovelace' })).toBeTruthy()
    const logins = screen.getByRole('region', { name: 'Linked logins' })
    expect(logins.textContent).toContain('Linked as ada@gh.test')
    expect(await within(logins).findByRole('button', { name: 'Link Google' })).toBeTruthy()
    const row = within(screen.getByRole('region', { name: 'Workspaces' })).getByText("Ada's workspace").closest('tr')!
    expect(row.textContent).toContain('owner')
    expect(row.textContent).toContain('3')
    expect(screen.getByText(/Signed in on 2 devices/)).toBeTruthy()
  })

  it('saves name and avatar', async () => {
    let sent: unknown
    serve(base, {
      'PATCH /me': (init) => {
        sent = JSON.parse(String(init.body))
        return new Response(JSON.stringify({ ...base.user, full_name: 'Ada L' }))
      },
    })
    renderPage()
    const name = await screen.findByLabelText('Display name')
    fireEvent.change(name, { target: { value: 'Ada L' } })
    fireEvent.click(screen.getByRole('button', { name: 'Save profile' }))
    await waitFor(() => expect(sent).toEqual({ full_name: 'Ada L', avatar_url: '' }))
  })

  it('checks the confirmation and shows a wrong current password', async () => {
    serve(base, {
      'PUT /me/password': () =>
        new Response(JSON.stringify({ error: { code: 'validation_failed', message: 'x', fields: { current_password: 'is incorrect' } } }), { status: 422 }),
    })
    renderPage()
    fireEvent.change(await screen.findByLabelText('Current password'), { target: { value: 'old-pass' } })
    fireEvent.change(screen.getByLabelText('New password'), { target: { value: 'new-pass-1' } })
    fireEvent.change(screen.getByLabelText('Confirm new password'), { target: { value: 'new-pass-2' } })
    fireEvent.click(screen.getByRole('button', { name: 'Change password' }))
    expect(await screen.findByText("Passwords don't match")).toBeTruthy()

    // Field puts its error inside the label, so the label text now ends with it.
    fireEvent.change(screen.getByLabelText(/^Confirm new password/), { target: { value: 'new-pass-1' } })
    fireEvent.click(screen.getByRole('button', { name: 'Change password' }))
    expect(await screen.findByText('is incorrect')).toBeTruthy()
  })

  it('lets a Google/GitHub-only user set a first password without a current one', async () => {
    let sent: unknown
    serve({ ...base, has_password: false }, {
      'PUT /me/password': (init) => {
        sent = JSON.parse(String(init.body))
        return new Response(null, { status: 204 })
      },
    })
    renderPage()
    fireEvent.change(await screen.findByLabelText('New password'), { target: { value: 'first-pass' } })
    expect(screen.queryByLabelText('Current password')).toBeNull()
    fireEvent.change(screen.getByLabelText('Confirm new password'), { target: { value: 'first-pass' } })
    fireEvent.click(screen.getByRole('button', { name: 'Set password' }))
    await waitFor(() => expect(sent).toEqual({ new_password: 'first-pass' }))
  })

  it('starts linking by going to the consent URL the server returns', async () => {
    const assign = vi.fn()
    vi.stubGlobal('location', { ...window.location, assign })
    serve(base, { 'POST /me/identities/google': () => new Response(JSON.stringify({ url: 'https://accounts.example/consent' })) })
    renderPage()
    fireEvent.click(await screen.findByRole('button', { name: 'Link Google' }))
    await waitFor(() => expect(assign).toHaveBeenCalledWith('https://accounts.example/consent'))
  })
})
