import { MutationCache, QueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { describeError, isApiError, isRetryable } from './api/errors'

declare module '@tanstack/react-query' {
  interface Register {
    // silent: the component shows the error itself (field errors, custom toast).
    mutationMeta: { silent?: boolean }
  }
}

export function createQueryClient(): QueryClient {
  return new QueryClient({
    mutationCache: new MutationCache({
      onError: (err, variables, _ctx, mutation) => {
        if (mutation.meta?.silent) return
        if (isApiError(err) && err.status === 0) {
          // The request never reached the server: offer to send it again with the same variables
          // (and so the same idempotency key). Re-running goes through the mutation's own callbacks.
          toast.error(describeError(err), {
            action: { label: 'Retry', onClick: () => void mutation.execute(variables).catch(() => undefined) },
          })
          return
        }
        toast.error(describeError(err))
      },
    }),
    defaultOptions: {
      queries: {
        staleTime: 10_000,
        retry: (count, err) => count < 3 && isRetryable(err),
      },
      mutations: { retry: 0 },
    },
  })
}

export const queryClient = createQueryClient()
