import { useEffect, useRef } from 'react'
import { useRouter } from '@tanstack/react-router'
import { refreshSession } from '@/api/auth'
import { useFinishAuth } from './LoginPage'

// The server lands here after Google/GitHub sign-in with the refresh cookie
// already set. Trade it for an access token, then go where the user was headed.
export function OAuthCallbackPage({ next }: { next?: string }) {
  const finish = useFinishAuth(next, { replace: true })
  const router = useRouter()
  const started = useRef(false)
  useEffect(() => {
    // Once only: each refresh rotates the cookie (StrictMode runs effects twice in dev).
    if (started.current) return
    started.current = true
    refreshSession().then(finish, () => {
      void router.navigate({ to: '/login', search: { oauth_error: 'failed' }, replace: true })
    })
  }, [finish, router])
  return <p className="p-6 text-sm text-zinc-500">Signing you in…</p>
}
