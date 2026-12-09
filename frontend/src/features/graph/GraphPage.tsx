import { useEffect, useMemo } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from '@tanstack/react-router'
import { Background, Controls, ReactFlow, useEdgesState, useNodesState } from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import { invalidateProject } from '../../api/invalidate'
import { addDependency, removeDependency } from '../../api/tasks'
import type { Graph, Job } from '../../api/types'
import { Async } from '../../ui/Async'
import { useGraph, useProjectJobs } from '../board/queries'
import { connectionToDep, edgeToDep, toFlow, type DepPair } from './layout'
import { TaskNode } from './TaskNode'

const nodeTypes = { task: TaskNode }
const EMPTY_JOBS: Job[] = []

export function GraphPage({ slug, projectId }: { slug: string; projectId: string }) {
  const graph = useGraph(projectId)
  const jobs = useProjectJobs(projectId)
  return <Async query={graph}>{(g) => <GraphCanvas slug={slug} projectId={projectId} graph={g} jobs={jobs.data ?? EMPTY_JOBS} />}</Async>
}

function GraphCanvas({ slug, projectId, graph, jobs }: { slug: string; projectId: string; graph: Graph; jobs: Job[] }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const flow = useMemo(() => toFlow(graph, jobs), [graph, jobs])
  const [nodes, setNodes, onNodesChange] = useNodesState(flow.nodes)
  const [edges, setEdges, onEdgesChange] = useEdgesState(flow.edges)

  useEffect(() => {
    setNodes(flow.nodes)
    setEdges(flow.edges)
  }, [flow, setNodes, setEdges])

  // The server checks for cycles; its 409 message reaches the user through the global toast.
  const add = useMutation({
    mutationFn: (v: DepPair) => addDependency(v.blocked, v.blocker),
    onSettled: () => invalidateProject(qc, projectId),
  })
  const remove = useMutation({
    mutationFn: (v: DepPair) => removeDependency(v.blocked, v.blocker),
    // React Flow already dropped the edge locally; a refetch of unchanged data wouldn't bring it back.
    onError: () => setEdges(flow.edges),
    onSettled: () => invalidateProject(qc, projectId),
  })

  if (graph.nodes.length === 0) {
    return <p className="p-6 text-sm text-zinc-500">No tasks yet. Create tasks on the board and they show up here.</p>
  }

  return (
    <div className="relative h-full" aria-label="Task graph" style={{ colorScheme: 'dark' }}>
      <ReactFlow
        nodes={nodes}
        edges={edges}
        nodeTypes={nodeTypes}
        onNodesChange={onNodesChange}
        onEdgesChange={onEdgesChange}
        isValidConnection={(c) => c.source !== c.target}
        onConnect={(c) => {
          const dep = connectionToDep(c)
          if (dep) add.mutate(dep)
        }}
        onEdgesDelete={(deleted) => deleted.forEach((e) => remove.mutate(edgeToDep(e)))}
        onNodeDoubleClick={(_event, node) =>
          navigate({ to: '/w/$slug/p/$projectId/board', params: { slug, projectId }, search: { task: node.id } })
        }
        nodesDraggable={false}
        fitView
      >
        <Background />
        <Controls showInteractive={false} />
      </ReactFlow>
      <p className="pointer-events-none absolute bottom-3 left-16 text-[11px] text-zinc-500">
        Drag from a task's right edge to another task to add a blocker. Select an edge and press Backspace to remove it.
      </p>
    </div>
  )
}
