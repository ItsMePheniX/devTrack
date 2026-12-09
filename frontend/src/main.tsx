import { StrictMode } from 'react'
import { createRoot } from 'react-dom/client'
import { QueryClientProvider } from '@tanstack/react-query'
import { RouterProvider } from '@tanstack/react-router'
import { setUnauthorizedHandler } from './api/client'
import { queryClient } from './queryClient'
import { createAppRouter } from './router'
import './index.css'

const router = createAppRouter(queryClient)

// Any 401 (expired or revoked token): drop cached data and go to /login, then come back.
setUnauthorizedHandler(() => {
  queryClient.clear()
  const here = window.location.pathname + window.location.search
  if (!here.startsWith('/login') && !here.startsWith('/register') && !here.startsWith('/auth/')) {
    void router.navigate({ to: '/login', search: { redirect: here } })
  }
})

createRoot(document.getElementById('root')!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <RouterProvider router={router} />
    </QueryClientProvider>
  </StrictMode>,
)
