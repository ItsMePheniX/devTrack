import { useMemo, useRef, useState } from 'react'
import { DragDropProvider, PointerSensor } from '@dnd-kit/react'
import { isSortable } from '@dnd-kit/react/sortable'
import { useBlocker, useNavigate } from '@tanstack/react-router'
import { TASK_STATUSES, type Task, type TaskStatus } from '../../api/types'
import { Async } from '../../ui/Async'
import type { Shortcut } from '../shortcuts/registry'
import { useShortcuts } from '../shortcuts/useShortcuts'
import { AgentDropZone, AGENT_ZONE_ID } from './AgentDropZone'
import { Column } from './Column'
import { HandoffModal } from './HandoffModal'
import { NewTaskModal } from './NewTaskModal'
import { discardMessage, TaskDrawer } from './TaskDrawer'
import { useBoard, useGraph, useMoveTask, useProjectJobs } from './queries'
import { buildCardContext, isStatus, moveFocus, normalizeColumns, type FocusDir } from './state'

// Pointer only: keyboard moves are the app's own shift+arrow shortcuts. The default
// sensor refuses to start on a card because the card's button is "interactive", so
// allow any press that lands inside the card.
const SENSORS = [
  PointerSensor.configure({
    preventActivation: (event, source) => !(event.target instanceof Element && !!source.element?.contains(event.target)),
  }),
]

export function BoardPage({ slug, projectId, openTaskId }: { slug: string; projectId: string; openTaskId?: string }) {
  const board = useBoard(projectId)
  return <Async query={board}>{() => <BoardView slug={slug} projectId={projectId} openTaskId={openTaskId} />}</Async>
}

function BoardView({ slug, projectId, openTaskId }: { slug: string; projectId: string; openTaskId?: string }) {
  const board = useBoard(projectId)
  const graph = useGraph(projectId)
  const jobs = useProjectJobs(projectId)
  const { move } = useMoveTask(projectId)
  const navigate = useNavigate()
  const [focusedId, setFocusedId] = useState<string | null>(null)
  const [creating, setCreating] = useState(false)
  const [handoffTask, setHandoffTask] = useState<Task | null>(null)
  // Dragging over cards makes dnd-kit move the card's DOM node and rewrite its sortable index, and
  // it only reverts on a canceled drag. A zone drop moves nothing, so remount the columns from data.
  const [columnsKey, setColumnsKey] = useState(0)

  const columns = useMemo(() => (board.data ? normalizeColumns(board.data) : []), [board.data])
  const ctx = useMemo(() => buildCardContext(columns, graph.data, jobs.data), [columns, graph.data, jobs.data])
  const tasks = useMemo(() => columns.flatMap((c) => c.tasks), [columns])
  const focused = tasks.find((t) => t.id === focusedId) ?? null

  // The drawer sets this while its form has unsaved edits. Escape and Close ask in the drawer;
  // any other way of leaving the open task (g b, another task, the sidebar, back) asks here.
  const drawerDirty = useRef(false)
  useBlocker({
    shouldBlockFn: ({ current, next }) => {
      if (!drawerDirty.current) return false
      const nextTask = (next.search as { task?: string }).task
      if (next.pathname === current.pathname && nextTask === openTaskId) return false
      const key = tasks.find((t) => t.id === openTaskId)?.key ?? 'this task'
      if (!window.confirm(discardMessage(key))) return true
      drawerDirty.current = false
      return false
    },
    enableBeforeUnload: () => drawerDirty.current,
  })

  const openTask = (id: string) =>
    navigate({ to: '/w/$slug/p/$projectId/board', params: { slug, projectId }, search: { task: id } })
  const focus = (dir: FocusDir) => setFocusedId((id) => moveFocus(columns, id, dir))
  const shiftFocused = (step: -1 | 1) => {
    if (!focused) return
    const j = TASK_STATUSES.indexOf(focused.status) + step
    if (j < 0 || j >= TASK_STATUSES.length) return
    move(focused, TASK_STATUSES[j], columns[j].tasks.length)
  }

  // Behind an open drawer the card shortcuts would move focus and tasks the user can't see.
  const cardShortcuts: Shortcut[] = openTaskId ? [] : [
    { id: 'board.down', keys: 'j', label: 'Next card', group: 'Board', hint: true, palette: false, run: () => focus('down') },
    { id: 'board.up', keys: 'k', label: 'Previous card', group: 'Board', palette: false, run: () => focus('up') },
    { id: 'board.left', keys: 'h', label: 'Card in the column to the left', group: 'Board', palette: false, run: () => focus('left') },
    { id: 'board.right', keys: 'l', label: 'Card in the column to the right', group: 'Board', palette: false, run: () => focus('right') },
    { id: 'board.open', keys: 'enter', label: 'Open focused task', group: 'Board', palette: false, run: () => focused && openTask(focused.id) },
    {
      id: 'board.moveRight', keys: 'shift+arrowright', group: 'Board', hint: true,
      label: focused ? `Move ${focused.key} right` : 'Move focused task right', run: () => shiftFocused(1),
    },
    {
      id: 'board.moveLeft', keys: 'shift+arrowleft', group: 'Board',
      label: focused ? `Move ${focused.key} left` : 'Move focused task left', run: () => shiftFocused(-1),
    },
    {
      id: 'board.handoff', keys: 'a', group: 'Board', hint: true,
      label: focused ? `Hand ${focused.key} to an agent` : 'Hand focused task to an agent',
      run: () => focused && setHandoffTask(focused),
    },
  ]
  useShortcuts([
    { id: 'board.new', keys: 'c', label: 'Create task', group: 'Board', hint: true, run: () => setCreating(true) },
    ...cardShortcuts,
  ])

  return (
    <div className="flex h-full flex-col gap-3 p-3">
      <DragDropProvider
        sensors={SENSORS}
        onDragEnd={(event) => {
          if (event.canceled) return
          const { source, target } = event.operation
          if (!source) return
          const task = tasks.find((t) => t.id === source.id)
          if (!task) return
          if (target?.id === AGENT_ZONE_ID) {
            setHandoffTask(task)
            setColumnsKey((k) => k + 1)
            return
          }

          let toStatus: TaskStatus | undefined
          let toIndex = 0
          if (isSortable(source) && isStatus(source.group) &&
              (source.group !== source.initialGroup || source.index !== source.initialIndex)) {
            toStatus = source.group
            toIndex = source.index
          } else if (target && isStatus(target.id) && target.id !== task.status) {
            // Dropped on an empty column.
            toStatus = target.id
            toIndex = columns.find((c) => c.status === target.id)!.tasks.length
          }
          if (toStatus) move(task, toStatus, toIndex)
        }}
      >
        <div key={columnsKey} className="grid min-h-0 flex-1 grid-cols-4 gap-3">
          {columns.map((c) => (
            <Column key={c.status} column={c} ctx={ctx} focusedId={focusedId} onOpen={openTask} onFocus={setFocusedId} />
          ))}
        </div>
        <AgentDropZone />
      </DragDropProvider>
      <NewTaskModal open={creating} onClose={() => setCreating(false)} projectId={projectId} tasks={tasks} />
      <HandoffModal slug={slug} projectId={projectId} task={handoffTask} onClose={() => setHandoffTask(null)} />
      {openTaskId && (
        <TaskDrawer
          taskId={openTaskId}
          projectId={projectId}
          tasks={tasks}
          dirtyRef={drawerDirty}
          onClose={() => navigate({ to: '/w/$slug/p/$projectId/board', params: { slug, projectId }, search: {} })}
        />
      )}
    </div>
  )
}
