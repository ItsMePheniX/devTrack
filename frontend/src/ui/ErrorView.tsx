import { describeError, isApiError } from '../api/errors'
import { Button } from './Button'

export function NotFound() {
  return <div className="p-6 text-sm text-zinc-400">This page doesn't exist, or you don't have access to it.</div>
}

// onRetry: re-runs the failed read; offered only when the request never reached the server.
export function ErrorView({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  if (isApiError(error) && error.status === 404) return <NotFound />
  return (
    <div role="alert" className="p-6 text-sm">
      <p className="text-zinc-200">{describeError(error)}</p>
      {isApiError(error) && error.requestId && (
        <p className="mt-1 font-mono text-xs text-zinc-500">Request ID: {error.requestId}</p>
      )}
      {onRetry && isApiError(error) && error.status === 0 && (
        <Button className="mt-3" onClick={onRetry}>Try again</Button>
      )}
    </div>
  )
}
