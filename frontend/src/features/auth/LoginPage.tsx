import { useQueryClient } from '@tanstack/react-query'
import { Link, useRouter } from '@tanstack/react-router'
import { qk } from '@/api/keys'
import { setToken } from '@/api/token'
import type { AuthResponse } from '@/api/types'
import { AuthLayout } from './AuthLayout'
import { LoginForm } from './LoginForm'
import { OAuthButtons, oauthErrorMessage } from './OAuthButtons'
import { safeRedirect } from './redirect'

// replace: drop the current page from history (the OAuth callback page).
export function useFinishAuth(redirectTo?: string, { replace = false } = {}) {
  const router = useRouter()
  const qc = useQueryClient()
  return (res: AuthResponse) => {
    setToken(res.token)
    qc.removeQueries({ queryKey: qk.me })
    const to = safeRedirect(redirectTo)
    if (replace) router.history.replace(to)
    else router.history.push(to)
  }
}

export function LoginPage({ redirectTo, oauthError }: { redirectTo?: string; oauthError?: string }) {
  const finish = useFinishAuth(redirectTo)
  return (
    <AuthLayout
      title="Log in"
      footer={<>No account? <Link to="/register" search={{ redirect: redirectTo }} className="text-link hover:underline">Create one</Link></>}
    >
      {oauthError && (
        <p role="alert" className="mb-3 rounded-md border border-red-900/60 bg-red-950/40 px-2.5 py-2 text-xs text-red-300">
          {oauthErrorMessage(oauthError)}
        </p>
      )}
      <OAuthButtons next={safeRedirect(redirectTo)} />
      <div className="mt-3">
        <LoginForm onSuccess={finish} />
      </div>
    </AuthLayout>
  )
}
