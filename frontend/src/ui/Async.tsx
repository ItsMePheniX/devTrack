import type { ReactNode } from 'react'
import type { UseQueryResult } from '@tanstack/react-query'
import { ErrorView } from './ErrorView'

export function Async<T>({ query, children }: { query: UseQueryResult<T>; children: (data: T) => ReactNode }) {
  if (query.isPending) return <p className="p-4 text-sm text-zinc-500">Loading…</p>
  if (query.isError) return <ErrorView error={query.error} onRetry={() => void query.refetch()} />
  return <>{children(query.data)}</>
}
