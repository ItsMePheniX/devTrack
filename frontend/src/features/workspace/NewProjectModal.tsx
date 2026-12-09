import { useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { newIdempotencyKey } from '../../api/client'
import { describeError, isApiError, isRetryable } from '../../api/errors'
import { qk } from '../../api/keys'
import { createProject } from '../../api/projects'
import type { CreateProjectInput } from '../../api/types'
import { Button } from '../../ui/Button'
import { Field, inputClass } from '../../ui/Field'
import { Modal } from '../../ui/Modal'

export function NewProjectModal({ slug, open, onClose }: { slug: string; open: boolean; onClose: () => void }) {
  const qc = useQueryClient()
  const [key, setKey] = useState('')
  const [name, setName] = useState('')
  const [description, setDescription] = useState('')
  const m = useMutation({
    meta: { silent: true },
    retry: (n, err) => n < 2 && isRetryable(err),
    mutationFn: (v: { input: CreateProjectInput; idem: string }) => createProject(slug, v.input, v.idem),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: qk.projects(slug) })
      close()
    },
  })
  const close = () => {
    setKey('')
    setName('')
    setDescription('')
    m.reset()
    onClose()
  }
  const fields = isApiError(m.error) ? m.error.fields : {}

  return (
    <Modal open={open} onClose={close} title="New project">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          m.mutate({ input: { key, name, description }, idem: newIdempotencyKey() })
        }}
      >
        <Field label="Key" error={fields.key}>
          <input className={`${inputClass} font-mono`} required autoFocus placeholder="API" maxLength={10}
            value={key} onChange={(e) => setKey(e.target.value.toUpperCase())} />
        </Field>
        <Field label="Name" error={fields.name}>
          <input className={inputClass} required placeholder="devTrack API" value={name} onChange={(e) => setName(e.target.value)} />
        </Field>
        <Field label="Description" error={fields.description}>
          <textarea className={inputClass} rows={3} value={description} onChange={(e) => setDescription(e.target.value)} />
        </Field>
        {m.error && Object.keys(fields).length === 0 && <p role="alert" className="text-xs text-red-400">{describeError(m.error)}</p>}
        <div className="flex justify-end gap-2">
          <Button onClick={close}>Cancel</Button>
          <Button type="submit" variant="primary" disabled={m.isPending}>Create project</Button>
        </div>
      </form>
    </Modal>
  )
}
