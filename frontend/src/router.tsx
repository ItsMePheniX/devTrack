import { Outlet, createRootRouteWithContext, createRoute, createRouter, redirect, useParams } from '@tanstack/react-router'
import type { QueryClient } from '@tanstack/react-query'
import { Toaster } from 'sonner'
import { me } from './api/auth'
import { isApiError } from './api/errors'
import { qk } from './api/keys'
import { getToken } from './api/token'
import { ErrorView, NotFound } from './ui/ErrorView'
import { LoginPage } from './features/auth/LoginPage'
import { OAuthCallbackPage } from './features/auth/OAuthCallbackPage'
import { RegisterPage } from './features/auth/RegisterPage'
import { AgentsPage } from './features/agents/AgentsPage'
import { BoardPage } from './features/board/BoardPage'
import { GraphPage } from './features/graph/GraphPage'
import { ReviewsPage } from './features/reviews/ReviewsPage'
import { ProfilePage } from './features/profile/ProfilePage'
import { AppShell } from './features/shell/AppShell'
import { WorkspaceHome } from './features/workspace/WorkspaceHome'

type AuthSearch = { redirect?: string; oauth_error?: string }
const authSearch = (s: Record<string, unknown>): AuthSearch => ({
  redirect: typeof s.redirect === 'string' ? s.redirect : undefined,
  oauth_error: typeof s.oauth_error === 'string' ? s.oauth_error : undefined,
})

const rootRoute = createRootRouteWithContext<{ queryClient: QueryClient }>()({
  component: () => (
    <>
      <Outlet />
      <Toaster theme="dark" position="bottom-right" />
    </>
  ),
  errorComponent: ({ error }) => <ErrorView error={error} />,
  notFoundComponent: () => <NotFound />,
})

const loginRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/login',
  validateSearch: authSearch,
  component: function LoginRoute() {
    const { redirect: to, oauth_error: oauthError } = loginRoute.useSearch()
    return <LoginPage redirectTo={to} oauthError={oauthError} />
  },
})

const registerRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/register',
  validateSearch: authSearch,
  component: function RegisterRoute() {
    const { redirect: to } = registerRoute.useSearch()
    return <RegisterPage redirectTo={to} />
  },
})

// Google/GitHub sign-in lands here (see backend oauth.go).
const oauthCallbackRoute = createRoute({
  getParentRoute: () => rootRoute,
  path: '/auth/callback',
  validateSearch: (s: Record<string, unknown>): { next?: string } => ({ next: typeof s.next === 'string' ? s.next : undefined }),
  component: function OAuthCallbackRoute() {
    const { next } = oauthCallbackRoute.useSearch()
    return <OAuthCallbackPage next={next} />
  },
})

// Every signed-in page sits under this layout: no token or a rejected one means /login.
const authedRoute = createRoute({
  getParentRoute: () => rootRoute,
  id: 'authed',
  beforeLoad: async ({ context, location }) => {
    const toLogin = () => redirect({ to: '/login', search: { redirect: location.href } })
    if (!getToken()) throw toLogin()
    try {
      return { me: await context.queryClient.ensureQueryData({ queryKey: qk.me, queryFn: () => me() }) }
    } catch (err) {
      if (isApiError(err) && err.status === 401) throw toLogin()
      throw err
    }
  },
})

const indexRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/',
  beforeLoad: ({ context }) => {
    const ws = context.me.workspaces
    const target = ws.find((w) => w.kind === 'personal') ?? ws[0]
    if (target) throw redirect({ to: '/w/$slug', params: { slug: target.slug } })
  },
  component: () => <p className="p-6 text-sm text-zinc-400">You're not in any workspace yet.</p>,
})

const workspaceRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/w/$slug',
  component: function WorkspaceRoute() {
    const { slug } = workspaceRoute.useParams()
    const { projectId } = useParams({ strict: false }) as { projectId?: string }
    return (
      <AppShell slug={slug} projectId={projectId}>
        <Outlet />
      </AppShell>
    )
  },
})

// Your own profile. It has no workspace of its own, so the shell shows your
// personal workspace (or the first one) around it.
const profileRoute = createRoute({
  getParentRoute: () => authedRoute,
  path: '/profile',
  validateSearch: (s: Record<string, unknown>): { linked?: string; oauth_error?: string } => ({
    linked: typeof s.linked === 'string' ? s.linked : undefined,
    oauth_error: typeof s.oauth_error === 'string' ? s.oauth_error : undefined,
  }),
  component: function ProfileRoute() {
    const { me: who } = profileRoute.useRouteContext()
    const { linked, oauth_error: oauthError } = profileRoute.useSearch()
    const ws = who.workspaces.find((w) => w.kind === 'personal') ?? who.workspaces[0]
    const page = <ProfilePage linked={linked} oauthError={oauthError} />
    return ws ? <AppShell slug={ws.slug}>{page}</AppShell> : page
  },
})

const workspaceIndexRoute = createRoute({
  getParentRoute: () => workspaceRoute,
  path: '/',
  component: function WorkspaceIndexRoute() {
    const { slug } = workspaceIndexRoute.useParams()
    return <WorkspaceHome slug={slug} />
  },
})

type BoardSearch = { task?: string }

const boardRoute = createRoute({
  getParentRoute: () => workspaceRoute,
  path: 'p/$projectId/board',
  validateSearch: (s: Record<string, unknown>): BoardSearch => ({
    task: typeof s.task === 'string' ? s.task : undefined,
  }),
  component: function BoardRoute() {
    const { slug, projectId } = boardRoute.useParams()
    const { task } = boardRoute.useSearch()
    return <BoardPage slug={slug} projectId={projectId} openTaskId={task} />
  },
})

const graphRoute = createRoute({
  getParentRoute: () => workspaceRoute,
  path: 'p/$projectId/graph',
  component: function GraphRoute() {
    const { slug, projectId } = graphRoute.useParams()
    return <GraphPage slug={slug} projectId={projectId} />
  },
})

const reviewsRoute = createRoute({
  getParentRoute: () => workspaceRoute,
  path: 'reviews',
  component: function ReviewsRoute() {
    const { slug } = reviewsRoute.useParams()
    return <ReviewsPage slug={slug} />
  },
})

const agentsRoute = createRoute({
  getParentRoute: () => workspaceRoute,
  path: 'agents',
  component: function AgentsRoute() {
    const { slug } = agentsRoute.useParams()
    return <AgentsPage slug={slug} />
  },
})

const routeTree = rootRoute.addChildren([
  loginRoute,
  registerRoute,
  oauthCallbackRoute,
  authedRoute.addChildren([indexRoute, profileRoute, workspaceRoute.addChildren([workspaceIndexRoute, boardRoute, graphRoute, reviewsRoute, agentsRoute])]),
])

export function createAppRouter(queryClient: QueryClient) {
  return createRouter({ routeTree, context: { queryClient }, defaultPreload: 'intent' })
}

declare module '@tanstack/react-router' {
  interface Register {
    router: ReturnType<typeof createAppRouter>
  }
}
