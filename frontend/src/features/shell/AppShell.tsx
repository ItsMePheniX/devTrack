import { useState, type ReactNode } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { Search } from 'lucide-react'
import { Link, useNavigate, useRouterState } from '@tanstack/react-router'
import { logout, me } from '../../api/auth'
import { qk } from '../../api/keys'
import { clearToken } from '../../api/token'
import { listProjects } from '../../api/projects'
import type { Workspace } from '../../api/types'
import { getWorkspace } from '../../api/workspaces'
import { Avatar } from '../../ui/Avatar'
import { Kbd, KeyCombo } from '../../ui/Kbd'
import { Logo } from '../../ui/Logo'
import { CommandPalette, type PaletteItem } from '../palette/CommandPalette'
import { useReviewQueue } from '../reviews/useReviewQueue'
import { ShortcutListener } from '../shortcuts/ShortcutListener'
import { ShortcutSheet } from '../shortcuts/ShortcutSheet'
import { useRegisteredShortcuts, useShortcuts } from '../shortcuts/useShortcuts'
import { Sidebar, type NavItem } from './Sidebar'

// Palette entries for every workspace the user belongs to other than the current one.
export function workspaceGoTo(workspaces: Workspace[], slug: string, go: (slug: string) => void): PaletteItem[] {
  return workspaces
    .filter((w) => w.slug !== slug)
    .map((w) => ({ id: `go.workspace.${w.slug}`, label: `Workspace: ${w.name}`, run: () => go(w.slug) }))
}

export function AppShell({ slug, projectId, children }: { slug: string; projectId?: string; children: ReactNode }) {
  const navigate = useNavigate()
  const pathname = useRouterState({ select: (s) => s.location.pathname })
  const workspace = useQuery({ queryKey: qk.workspace(slug), queryFn: () => getWorkspace(slug) })
  const projects = useQuery({ queryKey: qk.projects(slug), queryFn: () => listProjects(slug) })
  // Already in the cache: the authed route loads it before rendering.
  const meQuery = useQuery({ queryKey: qk.me, queryFn: () => me() })
  const workspaces = meQuery.data?.workspaces ?? []
  const reviewQueue = useReviewQueue(slug)
  const [sheetOpen, setSheetOpen] = useState(false)
  const [paletteOpen, setPaletteOpen] = useState(false)
  const [paletteMode, setPaletteMode] = useState<'all' | 'projects'>('all')
  const openPalette = (mode: 'all' | 'projects') => {
    setPaletteMode(mode)
    setPaletteOpen(true)
  }
  const changePalette = (open: boolean) => {
    setPaletteOpen(open)
    if (!open) setPaletteMode('all')
  }
  const project = projects.data?.find((p) => p.id === projectId)
  const targetProject = projectId ?? projects.data?.[0]?.id

  // One list drives the sidebar and the "g …" shortcuts.
  const nav: NavItem[] = [
    {
      id: 'home',
      label: 'Projects',
      keys: 'g h',
      active: pathname.replace(/\/$/, '') === `/w/${slug}`,
      go: () => navigate({ to: '/w/$slug', params: { slug } }),
    },
    {
      id: 'board',
      label: 'Board',
      keys: 'g b',
      active: pathname.endsWith('/board'),
      go: () => {
        if (targetProject) navigate({ to: '/w/$slug/p/$projectId/board', params: { slug, projectId: targetProject }, search: {} })
      },
    },
    {
      id: 'graph',
      label: 'Graph',
      keys: 'g g',
      active: pathname.endsWith('/graph'),
      go: () => {
        if (targetProject) navigate({ to: '/w/$slug/p/$projectId/graph', params: { slug, projectId: targetProject } })
      },
    },
    {
      id: 'reviews',
      label: 'Reviews',
      keys: 'g r',
      active: pathname.endsWith('/reviews'),
      badge: reviewQueue.jobs.length,
      go: () => navigate({ to: '/w/$slug/reviews', params: { slug } }),
    },
    {
      id: 'agents',
      label: 'Agents',
      keys: 'g a',
      active: pathname.endsWith('/agents'),
      go: () => navigate({ to: '/w/$slug/agents', params: { slug } }),
    },
  ]

  const projectGoTo: PaletteItem[] = (projects.data ?? []).flatMap((p) => [
    {
      id: `go.${p.id}.board`,
      label: `${p.name}: board`,
      run: () => navigate({ to: '/w/$slug/p/$projectId/board', params: { slug, projectId: p.id }, search: {} }),
    },
    {
      id: `go.${p.id}.graph`,
      label: `${p.name}: graph`,
      run: () => navigate({ to: '/w/$slug/p/$projectId/graph', params: { slug, projectId: p.id } }),
    },
  ])
  const goTo = [
    ...projectGoTo,
    ...workspaceGoTo(workspaces, slug, (s) => navigate({ to: '/w/$slug', params: { slug: s } })),
  ]

  useShortcuts([
    ...nav.map((n) => ({
      id: `nav.${n.id}`,
      keys: n.keys,
      label: `Go to ${n.label.toLowerCase()}`,
      group: 'Navigation' as const,
      run: n.go,
    })),
    { id: 'help', keys: '?', label: 'Show keyboard shortcuts', group: 'General', hint: true, run: () => setSheetOpen(true) },
    { id: 'palette', keys: 'mod+k', label: 'Open command palette', group: 'General', hint: true, palette: false, run: () => (paletteOpen ? changePalette(false) : openPalette('all')) },
    { id: 'switchProject', keys: 'g p', label: 'Switch project', group: 'Navigation', palette: false, run: () => openPalette('projects') },
  ])
  const hints = useRegisteredShortcuts().filter((s) => s.hint)
  const queryClient = useQueryClient()
  const openProfile: PaletteItem = { id: 'profile', label: 'Open profile', run: () => void navigate({ to: '/profile' }) }
  const logOut: PaletteItem = {
    id: 'logout',
    label: 'Log out',
    // Leave the authed pages first so no mounted query refetches without a token, then drop the data.
    run: () => {
      void logout() // reads the token synchronously, before it is cleared below
      clearToken()
      void navigate({ to: '/login' }).then(() => queryClient.clear())
    },
  }

  return (
    <div className="grid h-full grid-rows-[auto_1fr_auto]">
      {/* Three columns with equal sides, so the search bar sits in the true center. */}
      <header className="grid grid-cols-[1fr_minmax(0,32rem)_1fr] items-center gap-3 border-b border-zinc-800 px-3 py-2 text-sm">
        <div className="flex min-w-0 items-center gap-3">
          <Logo />
          <span className="truncate text-zinc-500">
            / {workspace.data?.name ?? slug}
            {project ? ` / ${project.name}` : ''}
          </span>
        </div>
        <button
          type="button"
          onClick={() => openPalette('all')}
          className="flex w-full items-center gap-2 rounded-md border border-zinc-800 bg-zinc-900/60 px-2.5 py-1 text-zinc-500 hover:border-zinc-700"
        >
          <Search className="size-3.5" aria-hidden="true" />
          <span className="flex-1 truncate text-left">Search or run a command</span>
          <Kbd>{navigator.platform.includes('Mac') ? 'Cmd K' : 'Ctrl K'}</Kbd>
        </button>
        <div className="flex justify-end">
          <Link
            to="/profile"
            aria-label="Your profile"
            title={meQuery.data ? `${meQuery.data.user.full_name} (profile)` : 'Profile'}
            className="rounded-full focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
          >
            <Avatar name={meQuery.data?.user.full_name ?? '?'} url={meQuery.data?.user.avatar_url} />
          </Link>
        </div>
      </header>
      <div className="grid min-h-0 grid-cols-[13rem_1fr]">
        <Sidebar nav={nav} slug={slug} projects={projects.data ?? []} currentProjectId={projectId} workspaces={workspaces} />
        <main className="min-h-0 overflow-auto">{children}</main>
      </div>
      <footer className="flex flex-wrap gap-4 border-t border-zinc-800 px-3 py-1 text-[11px] text-zinc-500">
        {hints.map((h) => (
          <span key={h.id} className="flex items-center gap-1">
            <KeyCombo keys={h.keys} /> {h.label}
          </span>
        ))}
      </footer>
      <ShortcutListener />
      <ShortcutSheet open={sheetOpen} onClose={() => setSheetOpen(false)} />
      <CommandPalette open={paletteOpen} onOpenChange={changePalette} goTo={goTo} extraActions={[openProfile, logOut]} mode={paletteMode} />
    </div>
  )
}
