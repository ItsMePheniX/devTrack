import { beforeEach, describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  RouterProvider, createMemoryHistory, createRootRoute, createRoute, createRouter,
} from '@tanstack/react-router'
import { getToken } from '@/api/token'
import { OAuthButtons, oauthErrorMessage } from './OAuthButtons'
import { OAuthCallbackPage } from './OAuthCallbackPage'

const fetchMock = vi.fn()
beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
  localStorage.clear()
})

const json = (body: unknown, status = 200) => new Response(JSON.stringify(body), { status })
const newClient = () => new QueryClient({ defaultOptions: { queries: { retry: false } } })

describe('OAuthButtons', () => {
  it('shows a link per configured provider that starts sign-in with the next path', async () => {
    fetchMock.mockResolvedValue(json({ providers: ['github', 'google'] }))
    render(<QueryClientProvider client={newClient()}><OAuthButtons next="/w/acme" /></QueryClientProvider>)
    const google = await screen.findByRole('link', { name: 'Continue with Google' })
    expect(google.getAttribute('href')).toMatch(/\/api\/v1\/auth\/oauth\/google\/start\?next=%2Fw%2Facme$/)
    expect(screen.getByRole('link', { name: 'Continue with GitHub' }).getAttribute('href')).toMatch(
      /\/api\/v1\/auth\/oauth\/github\/start\?next=%2Fw%2Facme$/,
    )
  })

  it('renders nothing when no provider is configured', async () => {
    fetchMock.mockResolvedValue(json({ providers: [] }))
    const { container } = render(<QueryClientProvider client={newClient()}><OAuthButtons next="/" /></QueryClientProvider>)
    await waitFor(() => expect(fetchMock).toHaveBeenCalled())
    expect(container.textContent).toBe('')
  })

  it('maps error codes to messages, with a fallback', () => {
    expect(oauthErrorMessage('email_unverified')).toMatch(/Verify your email/)
    expect(oauthErrorMessage('something-new')).toMatch(/Couldn't sign you in/)
  })
})

function renderCallback(next: string) {
  const root = createRootRoute()
  const callback = createRoute({
    getParentRoute: () => root,
    path: '/auth/callback',
    component: () => <OAuthCallbackPage next={next} />,
  })
  const login = createRoute({ getParentRoute: () => root, path: '/login', component: () => <p>login page</p> })
  const target = createRoute({ getParentRoute: () => root, path: '/w/acme', component: () => <p>workspace page</p> })
  const router = createRouter({
    routeTree: root.addChildren([callback, login, target]),
    history: createMemoryHistory({ initialEntries: ['/auth/callback'] }),
  })
  render(<QueryClientProvider client={newClient()}><RouterProvider router={router} /></QueryClientProvider>)
  return router
}

describe('OAuthCallbackPage', () => {
  it('trades the refresh cookie for a token once, then goes to next', async () => {
    fetchMock.mockResolvedValue(json({ token: 'tok', expires_at: '2030-01-01T00:00:00Z', user: { id: 'u' } }))
    const router = renderCallback('/w/acme')
    expect(await screen.findByText('workspace page')).toBeTruthy()
    expect(getToken()).toBe('tok')
    expect(fetchMock).toHaveBeenCalledOnce()
    expect(fetchMock.mock.calls[0][0]).toMatch(/\/api\/v1\/auth\/refresh$/)
    // The callback page was replaced, not pushed: Back doesn't re-run it.
    expect(router.history.length).toBe(1)
  })

  it('sends the user to the login page with an error when the refresh fails', async () => {
    fetchMock.mockResolvedValue(json({ error: { code: 'unauthorized', message: 'session expired' } }, 401))
    const router = renderCallback('/w/acme')
    expect(await screen.findByText('login page')).toBeTruthy()
    expect(router.state.location.search).toEqual({ oauth_error: 'failed' })
    expect(getToken()).toBeNull()
  })
})
