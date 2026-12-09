import { useEffect, useRef, useState, type ReactNode, type RefObject } from 'react'
import { toast } from 'sonner'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { newIdempotencyKey } from '../../api/client'
import { createComment, listComments } from '../../api/comments'
import { describeError, isApiError, isRetryable } from '../../api/errors'
import { invalidateProject } from '../../api/invalidate'
import { qk } from '../../api/keys'
import { addDependency, deleteTask, getTask, removeDependency, updateTask } from '../../api/tasks'
import { PRIORITIES, type Priority, type Task } from '../../api/types'
import { Async } from '../../ui/Async'
import { Button } from '../../ui/Button'
import { NotFound } from '../../ui/ErrorView'
import { Field, inputClass } from '../../ui/Field'
import { useShortcuts } from '../shortcuts/useShortcuts'
import { STATUS_LABEL } from './state'

export function blockerOptions(tasks: Task[], task: Task): Task[] {
  return tasks.filter((t) => t.id !== task.id && !task.blocked_by.includes(t.id))
}

export function discardMessage(key: string): string {
  return `Discard your unsaved changes to ${key}?`
}

export function TaskDrawer({
  taskId, projectId, tasks, onClose, dirtyRef: outerDirtyRef,
}: {
  taskId: string
  projectId: string
  tasks: Task[]
  onClose: () => void
  // True while the form has unsaved edits; the board reads it to block route changes.
  dirtyRef?: RefObject<boolean>
}) {
  const query = useQuery({ queryKey: qk.task(taskId), queryFn: () => getTask(taskId) })
  const ownDirtyRef = useRef(false)
  const dirtyRef = outerDirtyRef ?? ownDirtyRef
  // Closes without asking; for paths where the edits are gone anyway (the task was deleted).
  const discardAndClose = () => {
    dirtyRef.current = false
    onClose()
  }
  const requestClose = () => {
    if (dirtyRef.current && !window.confirm(discardMessage(query.data?.key ?? 'this task'))) return
    discardAndClose()
  }
  useShortcuts([{ id: 'drawer.close', keys: 'escape', label: 'Close task', group: 'Board', palette: false, run: requestClose }])

  return (
    <aside aria-label="Task details"
      onKeyDown={(e) => {
        // The global shortcut skips text fields; Escape there just leaves the field, the next one closes.
        if (e.key === 'Escape' && e.target instanceof HTMLElement && e.target.matches('input, textarea, select')) {
          e.target.blur()
        }
      }}
      className="fixed inset-y-0 right-0 z-10 w-[28rem] overflow-auto border-l border-zinc-800 bg-zinc-950 p-4 shadow-2xl">
      <div className="mb-3 flex justify-end">
        <Button variant="ghost" onClick={requestClose} aria-label="Close task">Close</Button>
      </div>
      <Async query={query}>
        {(task) =>
          task.project_id !== projectId ? (
            <NotFound />
          ) : (
            // Keyed on the id only: refetches must not reset what the user is typing.
            // Comments sit outside TaskDetails' own state, so a comment draft survives too.
            <TaskDetails key={task.id} task={task} projectId={projectId} tasks={tasks} onClose={discardAndClose}
              dirtyRef={dirtyRef} comments={<Comments taskId={task.id} />} />
          )
        }
      </Async>
    </aside>
  )
}

const CONFLICT_MESSAGE = 'This task was changed by someone else. Your edits are kept; save again to overwrite them.'

type EditableFields = Pick<Task, 'title' | 'description' | 'priority'>
const EDITABLE = ['title', 'description', 'priority'] as const

function fieldsOf(t: EditableFields): EditableFields {
  return { title: t.title, description: t.description, priority: t.priority }
}

// The form: what the user sees (local) and the last server values it is compared against (saved).
export interface FormState {
  local: EditableFields
  saved: EditableFields
}

// Fields whose local value differs from the last known server value.
export function changedFields(s: FormState): Partial<EditableFields> {
  const out: Partial<EditableFields> = {}
  for (const k of EDITABLE) if (s.local[k] !== s.saved[k]) Object.assign(out, { [k]: s.local[k] })
  return out
}

// New server values arrived (a refetch): take them for every field the user hasn't edited.
export function mergeServer(s: FormState, server: EditableFields): FormState {
  const local = { ...s.local }
  const saved = { ...s.saved }
  let changed = false
  for (const k of EDITABLE) {
    if (s.local[k] === s.saved[k] && s.saved[k] !== server[k]) {
      Object.assign(local, { [k]: server[k] })
      Object.assign(saved, { [k]: server[k] })
      changed = true
    }
  }
  return changed ? { local, saved } : s
}

// A save succeeded: the server values become saved. A field goes to the server value only if
// the user hasn't typed since (it still equals what was sent, or for unsent fields, what was saved).
export function applySaved(s: FormState, sent: Partial<EditableFields>, server: EditableFields): FormState {
  const local = { ...s.local }
  for (const k of EDITABLE) {
    const baseline = k in sent ? sent[k] : s.saved[k]
    if (s.local[k] === baseline) Object.assign(local, { [k]: server[k] })
  }
  return { local, saved: { ...server } }
}

function TaskDetails({
  task, projectId, tasks, onClose, dirtyRef, comments,
}: {
  task: Task
  projectId: string
  tasks: Task[]
  onClose: () => void
  dirtyRef: RefObject<boolean>
  comments: ReactNode
}) {
  const qc = useQueryClient()
  const [form, setForm] = useState<FormState>(() => ({ local: fieldsOf(task), saved: fieldsOf(task) }))
  const { title, description, priority } = form.local
  const setField = (patch: Partial<EditableFields>) => setForm((f) => ({ ...f, local: { ...f.local, ...patch } }))
  const byId = new Map(tasks.map((t) => [t.id, t]))

  // A refetch (or someone else's edit) updates untouched fields; fields the user edited stay.
  useEffect(() => {
    setForm((f) => mergeServer(f, { title: task.title, description: task.description, priority: task.priority }))
  }, [task.title, task.description, task.priority])

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: qk.task(task.id) })
    void invalidateProject(qc, projectId)
  }
  const save = useMutation({
    meta: { silent: true },
    mutationFn: (changes: Partial<EditableFields>) => {
      // The latest version the query knows, not the one from when this form mounted.
      const version = qc.getQueryData<Task>(qk.task(task.id))?.version ?? task.version
      return updateTask(task.id, { version, ...changes })
    },
    onSuccess: (updated, sent) => {
      setForm((f) => applySaved(f, sent, fieldsOf(updated)))
      qc.setQueryData(qk.task(task.id), updated)
    },
    onError: (err) => {
      if (isApiError(err) && err.status === 409) toast.error(CONFLICT_MESSAGE)
    },
    onSettled: refresh,
  })
  const addBlocker = useMutation({
    meta: { silent: true },
    mutationFn: (blockerId: string) => addDependency(task.id, blockerId),
    onError: (err) => {
      // A cycle is a 409 with the server's explanation; field errors (422) show next to the picker.
      if (isApiError(err) && err.status !== 422) toast.error(describeError(err))
    },
    onSettled: refresh,
  })
  const removeBlocker = useMutation({ mutationFn: (blockerId: string) => removeDependency(task.id, blockerId), onSettled: refresh })
  const remove = useMutation({
    mutationFn: () => deleteTask(task.id),
    onSuccess: () => {
      void invalidateProject(qc, projectId)
      onClose()
    },
  })
  const changes = changedFields(form)
  const dirty = Object.keys(changes).length > 0
  useEffect(() => {
    dirtyRef.current = dirty
  }, [dirty, dirtyRef])
  useEffect(() => () => {
    dirtyRef.current = false
  }, [dirtyRef])

  const saveErr = save.error
  const saveFields = isApiError(saveErr) && saveErr.status === 422 ? saveErr.fields : {}
  const saveGeneric = saveErr && !(isApiError(saveErr) && saveErr.status === 409) && Object.keys(saveFields).length === 0
  const blockerErr = addBlocker.error
  const blockerFields = isApiError(blockerErr) && blockerErr.status === 422 ? blockerErr.fields : null
  const blockerMessage = blockerFields
    ? Object.values(blockerFields).join(' ') || describeError(blockerErr)
    : null

  return (
    <div className="space-y-5 text-sm">
      <form
        className="space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          if (dirty) save.mutate(changes)
        }}
      >
        <p className="font-mono text-xs text-zinc-500">{task.key} · {STATUS_LABEL[task.status]}</p>
        <Field label="Title" error={saveFields.title}>
          <input className={inputClass} required value={title} onChange={(e) => setField({ title: e.target.value })} />
        </Field>
        <Field label="Description" error={saveFields.description}>
          <textarea className={inputClass} rows={5} value={description} onChange={(e) => setField({ description: e.target.value })} />
        </Field>
        <Field label="Priority" error={saveFields.priority}>
          <select className={inputClass} value={priority} onChange={(e) => setField({ priority: e.target.value as Priority })}>
            {PRIORITIES.map((p) => <option key={p} value={p}>{p.toLowerCase()}</option>)}
          </select>
        </Field>
        {saveGeneric && <p role="alert" className="text-xs text-red-400">{describeError(saveErr)}</p>}
        <Button type="submit" variant="primary" disabled={!dirty || save.isPending}>Save changes</Button>
      </form>

      <section className="space-y-2">
        <h3 className="text-xs text-zinc-500">Blocked by</h3>
        {task.blocked_by.length === 0 && <p className="text-zinc-500">Nothing blocks this task.</p>}
        <ul className="space-y-1">
          {task.blocked_by.map((id) => {
            const blocker = byId.get(id)
            return (
              <li key={id} className="flex items-center justify-between gap-2">
                {blocker ? (
                  <span><span className="font-mono text-xs text-zinc-500">{blocker.key}</span> {blocker.title}</span>
                ) : (
                  <span className="text-zinc-500">Unknown task</span>
                )}
                <Button variant="ghost" onClick={() => removeBlocker.mutate(id)}>Remove</Button>
              </li>
            )
          })}
        </ul>
        <select aria-label="Add blocker" className={inputClass} value=""
          onChange={(e) => e.target.value && addBlocker.mutate(e.target.value)}>
          <option value="">Add a blocker…</option>
          {blockerOptions(tasks, task).map((t) => <option key={t.id} value={t.id}>{t.key} {t.title}</option>)}
        </select>
        {blockerMessage && <p role="alert" className="text-xs text-red-400">{blockerMessage}</p>}
      </section>

      {comments}

      <Button variant="danger"
        onClick={() => window.confirm(`Delete ${task.key}? This can't be undone.`) && remove.mutate()}>
        Delete task
      </Button>
    </div>
  )
}

function Comments({ taskId }: { taskId: string }) {
  const qc = useQueryClient()
  const comments = useQuery({ queryKey: qk.comments(taskId), queryFn: () => listComments(taskId) })
  const [content, setContent] = useState('')
  const post = useMutation({
    retry: (n, err) => n < 2 && isRetryable(err),
    mutationFn: (v: { content: string; idem: string }) => createComment(taskId, v.content, v.idem),
    onSuccess: () => {
      setContent('')
      void qc.invalidateQueries({ queryKey: qk.comments(taskId) })
    },
  })

  return (
    <section className="space-y-2">
      <h3 className="text-xs text-zinc-500">Comments</h3>
      <Async query={comments}>
        {(list) => (
          <ul className="space-y-2">
            {list.map((c) => (
              <li key={c.id} className="rounded-md border border-zinc-800 p-2">
                <p className="text-xs text-zinc-500">
                  {c.author_name ?? 'Unknown'}{c.author_kind === 'agent' ? ' (agent)' : ''} · {new Date(c.created_at).toLocaleString()}
                </p>
                <p className="whitespace-pre-wrap text-zinc-200">{c.content}</p>
              </li>
            ))}
          </ul>
        )}
      </Async>
      <form
        className="space-y-2"
        onSubmit={(e) => {
          e.preventDefault()
          if (content.trim()) post.mutate({ content, idem: newIdempotencyKey() })
        }}
      >
        <textarea aria-label="New comment" className={inputClass} rows={2} placeholder="Add a comment"
          value={content} onChange={(e) => setContent(e.target.value)} />
        <Button type="submit" disabled={post.isPending || !content.trim()}>Comment</Button>
      </form>
    </section>
  )
}
