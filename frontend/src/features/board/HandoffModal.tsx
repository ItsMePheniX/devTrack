import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { newIdempotencyKey } from '../../api/client'
import { describeError, isApiError, isRetryable } from '../../api/errors'
import { invalidateProject } from '../../api/invalidate'
import { createJob } from '../../api/jobs'
import type { CreateJobInput, Task } from '../../api/types'
import { Button } from '../../ui/Button'
import { Field, inputClass } from '../../ui/Field'
import { Modal } from '../../ui/Modal'
import { useAgents } from '../agents/useAgents'

export interface HandoffValues {
  agentId: string
  rules: string
  maxAttempts: number
}

export function capitalize(s: string): string {
  return s.charAt(0).toUpperCase() + s.slice(1)
}

export function validateHandoff(v: HandoffValues): Record<string, string> {
  const errors: Record<string, string> = {}
  if (!v.agentId) errors.agent_id = 'Pick an agent'
  if (!Number.isInteger(v.maxAttempts) || v.maxAttempts < 1 || v.maxAttempts > 10) errors.max_attempts = 'Use a whole number from 1 to 10'
  if (v.rules.length > 10_000) errors.rules = 'Keep rules under 10,000 characters'
  return errors
}

export function HandoffModal({
  slug, projectId, task, onClose,
}: {
  slug: string
  projectId: string
  task: Task | null
  onClose: () => void
}) {
  const qc = useQueryClient()
  const agents = useAgents(slug)
  const [agentId, setAgentId] = useState('')
  const [rules, setRules] = useState('')
  const [maxAttempts, setMaxAttempts] = useState(3)
  const [localErrors, setLocalErrors] = useState<Record<string, string>>({})

  const m = useMutation({
    meta: { silent: true },
    // 429 here means the agent's queue is full: show the server's message now instead of retrying.
    retry: (n, err) => n < 2 && isRetryable(err) && !(isApiError(err) && err.status === 429),
    mutationFn: (v: { taskId: string; input: CreateJobInput; idem: string }) => createJob(v.taskId, v.input, v.idem),
    onSuccess: () => {
      const agent = agents.data?.find((a) => a.user_id === agentId)
      toast.success(`${task?.key} handed to ${agent?.full_name ?? 'the agent'}`)
      void invalidateProject(qc, projectId)
      close()
    },
  })
  const close = () => {
    setAgentId('')
    setRules('')
    setMaxAttempts(3)
    setLocalErrors({})
    m.reset()
    onClose()
  }
  const errors = { ...localErrors, ...(isApiError(m.error) ? m.error.fields : {}) }
  const list = agents.data ?? []

  return (
    <Modal open={task !== null} onClose={close} title={task ? `Hand ${task.key} to an agent` : 'Hand to an agent'}>
      {list.length === 0 ? (
        <p className="text-sm text-zinc-400">This workspace has no agents yet. Create one on the Agents page first.</p>
      ) : (
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault()
            if (!task) return
            const found = validateHandoff({ agentId, rules, maxAttempts })
            setLocalErrors(found)
            if (Object.keys(found).length > 0) return
            m.mutate({ taskId: task.id, input: { agent_id: agentId, rules, max_attempts: maxAttempts }, idem: newIdempotencyKey() })
          }}
        >
          <Field label="Agent" error={errors.agent_id}>
            <select className={inputClass} autoFocus value={agentId} onChange={(e) => setAgentId(e.target.value)}>
              <option value="">Pick an agent…</option>
              {list.map((a) => <option key={a.user_id} value={a.user_id}>{a.full_name}</option>)}
            </select>
          </Field>
          <Field label="Rules" error={errors.rules}>
            <textarea className={inputClass} rows={4} placeholder="Tests only. Don't change the schema."
              value={rules} onChange={(e) => setRules(e.target.value)} />
          </Field>
          <Field label="Max attempts" error={errors.max_attempts}>
            <input className={inputClass} type="number" min={1} max={10} step={1}
              value={maxAttempts} onChange={(e) => setMaxAttempts(Number(e.target.value))} />
          </Field>
          {m.error && !(isApiError(m.error) && Object.keys(m.error.fields).length > 0) && (
            <p role="alert" className="text-xs text-red-400">{isApiError(m.error) && m.error.status === 429 ? capitalize(m.error.message) : describeError(m.error)}</p>
          )}
          <div className="flex justify-end gap-2">
            <Button onClick={close}>Cancel</Button>
            <Button type="submit" variant="primary" disabled={m.isPending}>Hand off</Button>
          </div>
        </form>
      )}
    </Modal>
  )
}
