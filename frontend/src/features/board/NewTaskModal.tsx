import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { newIdempotencyKey } from '../../api/client'
import { describeError, isApiError, isRetryable } from '../../api/errors'
import { invalidateProject } from '../../api/invalidate'
import { createTask } from '../../api/tasks'
import { PRIORITIES, type CreateTaskInput, type Priority, type Task } from '../../api/types'
import { Button } from '../../ui/Button'
import { Field, inputClass } from '../../ui/Field'
import { Modal } from '../../ui/Modal'

export function NewTaskModal({
  open, onClose, projectId, tasks,
}: {
  open: boolean
  onClose: () => void
  projectId: string
  tasks: Task[]
}) {
  const qc = useQueryClient()
  const [title, setTitle] = useState('')
  const [description, setDescription] = useState('')
  const [priority, setPriority] = useState<Priority>('MEDIUM')
  const [blockedBy, setBlockedBy] = useState<string[]>([])

  const m = useMutation({
    meta: { silent: true },
    retry: (n, err) => n < 2 && isRetryable(err),
    mutationFn: (v: { input: CreateTaskInput; idem: string }) => createTask(projectId, v.input, v.idem),
    onSuccess: () => {
      void invalidateProject(qc, projectId)
      close()
    },
  })
  const close = () => {
    setTitle('')
    setDescription('')
    setPriority('MEDIUM')
    setBlockedBy([])
    m.reset()
    onClose()
  }
  const fields = isApiError(m.error) ? m.error.fields : {}

  return (
    <Modal open={open} onClose={close} title="New task">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          m.mutate({ input: { title, description, priority, blocked_by: blockedBy }, idem: newIdempotencyKey() })
        }}
      >
        <Field label="Title" error={fields.title}>
          <input className={inputClass} required autoFocus placeholder="Add rate limiting to login"
            value={title} onChange={(e) => setTitle(e.target.value)} />
        </Field>
        <Field label="Description" error={fields.description}>
          <textarea className={inputClass} rows={3} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
        <Field label="Priority" error={fields.priority}>
          <select className={inputClass} value={priority} onChange={(e) => setPriority(e.target.value as Priority)}>
            {PRIORITIES.map((p) => <option key={p} value={p}>{p.toLowerCase()}</option>)}
          </select>
        </Field>
        {tasks.length > 0 && (
          <Field label="Blocked by" error={fields.blocked_by}>
            <select multiple size={Math.min(5, tasks.length)} className={inputClass} value={blockedBy}
              onChange={(e) => setBlockedBy([...e.target.selectedOptions].map((o) => o.value))}>
              {tasks.map((t) => <option key={t.id} value={t.id}>{t.key} {t.title}</option>)}
            </select>
          </Field>
        )}
        {m.error && Object.keys(fields).length === 0 && <p role="alert" className="text-xs text-red-400">{describeError(m.error)}</p>}
        <div className="flex justify-end gap-2">
          <Button onClick={close}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={m.isPending}>Create task</Button>
        </div>
      </form>
    </Modal>
  )
}
