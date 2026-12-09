import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { newIdempotencyKey } from '../../api/client'
import { describeError, isApiError, isRetryable } from '../../api/errors'
import { qk } from '../../api/keys'
import type { AgentKeyResponse } from '../../api/types'
import { createAgent, rotateAgentKey } from '../../api/workspaces'
import { Async } from '../../ui/Async'
import { Button } from '../../ui/Button'
import { Field, inputClass } from '../../ui/Field'
import { KeyReveal } from './KeyReveal'
import { useAgents } from './useAgents'

export function AgentsPage({ slug }: { slug: string }) {
  const qc = useQueryClient()
  const agents = useAgents(slug)
  const [name, setName] = useState('')
  const [revealed, setRevealed] = useState<AgentKeyResponse | null>(null)

  const create = useMutation({
    meta: { silent: true },
    retry: (n, err) => n < 2 && isRetryable(err),
    mutationFn: (v: { name: string; idem: string }) => createAgent(slug, v.name, v.idem),
    onSuccess: (res) => {
      setName('')
      setRevealed(res)
      void qc.invalidateQueries({ queryKey: qk.members(slug) })
    },
  })
  const rotate = useMutation({ mutationFn: (agentId: string) => rotateAgentKey(slug, agentId), onSuccess: setRevealed })
  const fields = isApiError(create.error) ? create.error.fields : {}

  return (
    <div className="mx-auto max-w-3xl space-y-4 p-6 text-sm">
      <h1 className="text-base font-medium text-zinc-100">Agents</h1>
      <p className="text-zinc-500">Agents work on tasks you hand them and wait for your review. Each one signs in with its own API key.</p>

      {revealed && (
        <KeyReveal key={revealed.api_key} name={revealed.agent.full_name} apiKey={revealed.api_key} note={revealed.note} onDone={() => {
          setRevealed(null)
          create.reset()
          rotate.reset()
        }} />
      )}

      <form
        className="flex items-end gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          create.mutate({ name, idem: newIdempotencyKey() })
        }}
      >
        <div className="flex-1">
          <Field label="Agent name" error={fields.name}>
            <input className={inputClass} required placeholder="build-agent" value={name} onChange={(e) => setName(e.target.value)} />
          </Field>
        </div>
        <Button type="submit" variant="primary" disabled={create.isPending || revealed !== null}>Create agent</Button>
      </form>
      {create.error && Object.keys(fields).length === 0 && <p role="alert" className="text-xs text-red-400">{describeError(create.error)}</p>}

      <Async query={agents}>
        {(list) =>
          list.length === 0 ? (
            <p className="text-zinc-500">No agents yet. Create one to start handing off tasks.</p>
          ) : (
            <ul className="divide-y divide-zinc-800 rounded-lg border border-zinc-800">
              {list.map((a) => (
                <li key={a.user_id} className="flex items-center justify-between px-3 py-2">
                  <span>
                    <span className="text-zinc-100">{a.full_name}</span>
                    <span className="ml-2 text-xs text-zinc-500">added {new Date(a.joined_at).toLocaleDateString()}</span>
                  </span>
                  <Button
                    disabled={revealed !== null || rotate.isPending}
                    onClick={() =>
                      window.confirm(`Rotate the key for ${a.full_name}? The old key stops working right away.`) &&
                      rotate.mutate(a.user_id)
                    }
                  >
                    Rotate key
                  </Button>
                </li>
              ))}
            </ul>
          )
        }
      </Async>
    </div>
  )
}
