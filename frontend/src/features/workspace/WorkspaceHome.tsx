import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { qk } from '../../api/keys'
import { listProjects } from '../../api/projects'
import { Async } from '../../ui/Async'
import { Button } from '../../ui/Button'
import { KeyCombo } from '../../ui/Kbd'
import { useShortcuts } from '../shortcuts/useShortcuts'
import { NewProjectModal } from './NewProjectModal'

export function WorkspaceHome({ slug }: { slug: string }) {
  const projects = useQuery({ queryKey: qk.projects(slug), queryFn: () => listProjects(slug) })
  const [creating, setCreating] = useState(false)
  useShortcuts([{ id: 'home.newProject', keys: 'c', label: 'Create project', group: 'General', hint: true, run: () => setCreating(true) }])

  return (
    <div className="mx-auto max-w-3xl space-y-4 p-6">
      <div className="flex items-center justify-between">
        <h1 className="text-base font-medium text-zinc-100">Projects</h1>
        <Button onClick={() => setCreating(true)}>New project <KeyCombo keys="c" /></Button>
      </div>
      <Async query={projects}>
        {(list) =>
          list.length === 0 ? (
            <div className="rounded-lg border border-dashed border-zinc-800 p-6 text-sm">
              <p className="text-zinc-200">Start your first project</p>
              <p className="text-zinc-500">A project holds a board of tasks and the graph of what blocks what.</p>
            </div>
          ) : (
            <ul className="divide-y divide-zinc-800 rounded-lg border border-zinc-800">
              {list.map((p) => (
                <li key={p.id}>
                  <Link
                    to="/w/$slug/p/$projectId/board"
                    params={{ slug, projectId: p.id }}
                    search={{}}
                    className="flex items-center gap-3 px-3 py-2 text-sm hover:bg-zinc-900"
                  >
                    <span className="font-mono text-xs text-zinc-500">{p.key}</span>
                    <span className="text-zinc-100">{p.name}</span>
                    <span className="truncate text-zinc-500">{p.description}</span>
                  </Link>
                </li>
              ))}
            </ul>
          )
        }
      </Async>
      <NewProjectModal slug={slug} open={creating} onClose={() => setCreating(false)} />
    </div>
  )
}
