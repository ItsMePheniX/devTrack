import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { describeError, isApiError } from '../../api/errors'
import { invalidateProject } from '../../api/invalidate'
import { reviewJob } from '../../api/jobs'
import { qk } from '../../api/keys'
import { getTask } from '../../api/tasks'
import type { Job, ReviewDecision } from '../../api/types'
import { Button } from '../../ui/Button'
import { cn } from '@/lib/utils'
import { inputClass } from '../../ui/Field'
import { Kbd } from '../../ui/Kbd'
import { useAgents } from '../agents/useAgents'
import { useShortcuts } from '../shortcuts/useShortcuts'
import { useReviewQueue } from './useReviewQueue'

const DONE_LABEL: Record<ReviewDecision, string> = {
  approve: 'Approved',
  reject: 'Rejected',
  request_changes: 'Requested changes on',
}

export function ReviewsPage({ slug }: { slug: string }) {
  const queue = useReviewQueue(slug)
  // The sidebar badge keeps these lists cached; opening the inbox should always show fresh work.
  const qc = useQueryClient()
  useEffect(() => {
    void qc.invalidateQueries({ queryKey: qk.allJobs })
  }, [qc])
  const { isPending, isError } = queue
  // Just-reviewed ids stay hidden until the server stops listing them.
  const [reviewed, setReviewed] = useState<ReadonlySet<string>>(new Set())
  const jobs = queue.jobs.filter((j) => !reviewed.has(j.id))
  useEffect(() => {
    if (isPending || isError) return
    setReviewed((prev) => {
      const live = new Set(queue.jobs.map((j) => j.id))
      const next = new Set([...prev].filter((id) => live.has(id)))
      return next.size === prev.size ? prev : next
    })
  }, [queue.jobs, isPending, isError])
  const markReviewed = (id: string) => setReviewed((prev) => new Set(prev).add(id))
  const [selectedId, setSelectedId] = useState<string | null>(null)
  const selected = jobs.find((j) => j.id === selectedId) ?? jobs[0] ?? null

  const step = (delta: 1 | -1) => {
    if (jobs.length === 0) return
    const i = selected ? jobs.indexOf(selected) : -1
    setSelectedId(jobs[Math.max(0, Math.min(jobs.length - 1, i + delta))].id)
  }
  useShortcuts([
    { id: 'reviews.next', keys: 'j', label: 'Next job', group: 'Reviews', palette: false, run: () => step(1) },
    { id: 'reviews.prev', keys: 'k', label: 'Previous job', group: 'Reviews', palette: false, run: () => step(-1) },
  ])

  if (isPending) return <p className="p-4 text-sm text-zinc-500">Loading…</p>
  const loadError = isError && (
    <p role="alert" className="p-2 text-sm text-red-400">
      Some projects failed to load. Reload the page to try again.
    </p>
  )
  if (jobs.length === 0) {
    if (isError) return <div className="p-4">{loadError}</div>
    return (
      <div className="p-6 text-sm">
        <p className="text-zinc-200">Nothing to review</p>
        <p className="text-zinc-500">When an agent finishes a task, it shows up here for you to approve.</p>
      </div>
    )
  }

  return (
    <div className="grid h-full grid-cols-[18rem_1fr]">
      <div className="min-h-0 overflow-auto border-r border-zinc-800">
        {loadError}
        <ul aria-label="Jobs awaiting review" className="space-y-1.5 p-2">
          {jobs.map((j) => (
            <QueueItem key={j.id} job={j} slug={slug} selected={j.id === selected?.id} onSelect={() => setSelectedId(j.id)} />
          ))}
        </ul>
      </div>
      {selected && (
        <ReviewPanel
          key={selected.id}
          job={selected}
          slug={slug}
          onReviewed={() => {
            markReviewed(selected.id)
            const i = jobs.indexOf(selected)
            setSelectedId(jobs[i + 1]?.id ?? jobs[i - 1]?.id ?? null)
          }}
        />
      )}
    </div>
  )
}

function QueueItem({ job, slug, selected, onSelect }: { job: Job; slug: string; selected: boolean; onSelect: () => void }) {
  const task = useQuery({ queryKey: qk.task(job.task_id), queryFn: () => getTask(job.task_id) })
  const agents = useAgents(slug)
  const agent = agents.data?.find((a) => a.user_id === job.agent_id)
  return (
    <li>
      <button
        type="button"
        onClick={onSelect}
        aria-current={selected ? 'true' : undefined}
        className={cn(
          'w-full rounded-md border bg-zinc-900 px-2.5 py-2 text-left text-sm',
          selected ? 'border-ring' : 'border-zinc-800 hover:border-zinc-700',
        )}
      >
        <span className="block font-mono text-[11px] text-zinc-500">{task.data?.key ?? '…'}</span>
        <span className="block truncate text-zinc-100">{task.data?.title ?? 'Loading…'}</span>
        <span className="block text-[11px] text-zinc-500">
          {agent?.full_name ?? 'agent'}, {new Date(job.updated_at).toLocaleString()}
        </span>
      </button>
    </li>
  )
}

function ReviewPanel({ job, slug, onReviewed }: { job: Job; slug: string; onReviewed: () => void }) {
  const qc = useQueryClient()
  const task = useQuery({ queryKey: qk.task(job.task_id), queryFn: () => getTask(job.task_id) })
  const agents = useAgents(slug)
  const agent = agents.data?.find((a) => a.user_id === job.agent_id)
  const [note, setNote] = useState('')
  const [noteError, setNoteError] = useState<string>()

  const m = useMutation({
    mutationFn: (decision: ReviewDecision) => reviewJob(job.id, decision, note),
    meta: { silent: true },
    onError: (err) => {
      if (isApiError(err) && err.status === 409) {
        void qc.invalidateQueries({ queryKey: qk.allJobs })
        onReviewed()
        toast.error('This job was already reviewed. The list has been refreshed.')
      } else {
        toast.error(describeError(err))
      }
    },
    onSuccess: (_job, decision) => {
      toast.success(`${DONE_LABEL[decision]} ${task.data?.key ?? 'the job'}`)
      void qc.invalidateQueries({ queryKey: qk.allJobs })
      void qc.invalidateQueries({ queryKey: qk.task(job.task_id) })
      void invalidateProject(qc, job.project_id)
      onReviewed()
    },
  })
  const decide = (d: ReviewDecision) => {
    if (m.isPending) return
    if (d === 'request_changes' && !note.trim()) {
      setNoteError('Say what the agent should change')
      return
    }
    m.mutate(d)
  }
  useShortcuts([
    { id: 'review.approve', keys: 'a', label: 'Approve job', group: 'Reviews', hint: true, run: () => decide('approve') },
    { id: 'review.changes', keys: 'r', label: 'Request changes', group: 'Reviews', hint: true, run: () => decide('request_changes') },
    { id: 'review.reject', keys: 'x', label: 'Reject job', group: 'Reviews', hint: true, run: () => decide('reject') },
  ])

  return (
    <section aria-label="Review" className="space-y-3 overflow-auto p-4 text-sm">
      <div>
        <p className="font-mono text-xs text-zinc-500">{task.data?.key}</p>
        <h2 className="text-base text-zinc-100">{task.data?.title}</h2>
        <p className="text-xs text-zinc-500">
          {agent?.full_name ?? 'Agent'} · attempt {job.attempts} of {job.max_attempts}
        </p>
      </div>
      <div>
        <h3 className="text-xs text-zinc-500">Rules</h3>
        <p className="whitespace-pre-wrap text-zinc-300">{job.rules || 'No rules given.'}</p>
      </div>
      <div>
        <h3 className="text-xs text-zinc-500">Result</h3>
        <pre className="whitespace-pre-wrap rounded-md bg-zinc-900 p-3 font-mono text-xs text-zinc-200">{job.result ?? 'No output.'}</pre>
      </div>
      <label className="block space-y-1">
        <span className="text-xs text-zinc-500">Note to the agent</span>
        <textarea
          className={inputClass}
          rows={3}
          placeholder="Needed for request changes"
          value={note}
          onChange={(e) => {
            setNote(e.target.value)
            setNoteError(undefined)
          }}
        />
        {noteError && <span className="block text-xs text-red-400">{noteError}</span>}
      </label>
      <div className="flex gap-2">
        <Button variant="primary" onClick={() => decide('approve')} disabled={m.isPending}>Approve <Kbd>a</Kbd></Button>
        <Button onClick={() => decide('request_changes')} disabled={m.isPending}>Request changes <Kbd>r</Kbd></Button>
        <Button variant="danger" onClick={() => decide('reject')} disabled={m.isPending}>Reject <Kbd>x</Kbd></Button>
      </div>
    </section>
  )
}
