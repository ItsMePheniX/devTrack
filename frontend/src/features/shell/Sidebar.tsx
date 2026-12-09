import { Link } from '@tanstack/react-router'
import type { Project, Workspace } from '../../api/types'
import { cn } from '@/lib/utils'
import { KeyCombo } from '../../ui/Kbd'

export interface NavItem {
  id: string
  label: string
  keys: string
  active: boolean
  go: () => void
  badge?: number
}

export function Sidebar({
  nav,
  slug,
  projects,
  currentProjectId,
  workspaces = [],
}: {
  nav: NavItem[]
  slug: string
  projects: Project[]
  currentProjectId?: string
  workspaces?: Workspace[]
}) {
  return (
    <nav aria-label="Workspace" className="space-y-4 overflow-auto border-r border-zinc-800 p-2 text-sm">
      <ul className="space-y-0.5">
        {nav.map((n) => (
          <li key={n.id}>
            <button
              type="button"
              onClick={n.go}
              aria-current={n.active ? 'page' : undefined}
              className={cn(
                'flex w-full items-center justify-between rounded px-2 py-1 text-left',
                n.active ? 'bg-primary/15 text-link' : 'text-zinc-400 hover:bg-zinc-900',
              )}
            >
              <span>{n.label}</span>
              {n.badge ? (
                <span className="rounded bg-primary px-1.5 text-xs font-medium text-primary-foreground">{n.badge}</span>
              ) : (
                <KeyCombo keys={n.keys} />
              )}
            </button>
          </li>
        ))}
      </ul>
      <div>
        <p className="px-2 pb-1 text-xs text-zinc-500">Projects</p>
        <ul className="space-y-0.5">
          {projects.map((p) => (
            <li key={p.id}>
              <Link
                to="/w/$slug/p/$projectId/board"
                params={{ slug, projectId: p.id }}
                search={{}}
                className={cn(
                  'block truncate rounded px-2 py-1',
                  p.id === currentProjectId ? 'bg-zinc-900 text-zinc-100' : 'text-zinc-400 hover:bg-zinc-900',
                )}
              >
                <span className="font-mono text-xs text-zinc-500">{p.key}</span> {p.name}
              </Link>
            </li>
          ))}
        </ul>
      </div>
      {workspaces.length > 0 && (
        <div>
          <p className="px-2 pb-1 text-xs text-zinc-500">Workspaces</p>
          <ul className="space-y-0.5">
            {workspaces.map((w) => {
              const current = w.slug === slug
              return (
                <li key={w.id}>
                  <Link
                    to="/w/$slug"
                    params={{ slug: w.slug }}
                    aria-current={current ? 'true' : undefined}
                    className={cn(
                      'flex items-center justify-between gap-2 rounded px-2 py-1',
                      current ? 'bg-zinc-900 text-zinc-100' : 'text-zinc-400 hover:bg-zinc-900',
                    )}
                  >
                    <span className="truncate">{w.name}</span>
                    <span className="text-xs text-zinc-500">{current ? 'current' : w.kind}</span>
                  </Link>
                </li>
              )
            })}
          </ul>
        </div>
      )}
    </nav>
  )
}
