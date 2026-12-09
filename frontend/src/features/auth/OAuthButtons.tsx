import { useQuery } from '@tanstack/react-query'
import { qk } from '@/api/keys'
import { oauthProviders, oauthStartURL, type OAuthProvider } from '@/api/auth'
import { cn } from '@/lib/utils'

const LABEL: Record<OAuthProvider, string> = { google: 'Continue with Google', github: 'Continue with GitHub' }

// Messages for /login?oauth_error=<code> (codes come from the backend's oauth.go).
const ERRORS: Record<string, string> = {
  denied: 'Sign-in was cancelled.',
  state: 'That sign-in link expired. Try again.',
  email_unverified: 'Verify your email with the provider first, then try again.',
  already_linked: 'Your account is already linked to a different login from this provider.',
}

export function oauthErrorMessage(code: string): string {
  return ERRORS[code] ?? "Couldn't sign you in with that provider. Try again."
}

// One button per configured provider, then an "or" divider. Renders nothing
// when the server has no providers (or can't be reached): the form still works.
export function OAuthButtons({ next }: { next: string }) {
  const q = useQuery({ queryKey: qk.authProviders, queryFn: oauthProviders, staleTime: Infinity, retry: false, meta: { silent: true } })
  const providers = q.data?.providers ?? []
  if (providers.length === 0) return null
  return (
    <div className="space-y-3">
      {providers.map((p) => (
        // A plain link: the sign-in is a full-page trip to the provider and back.
        <a
          key={p}
          href={oauthStartURL(p, next)}
          className={cn(
            'flex w-full items-center justify-center gap-2 rounded-md border border-zinc-700 px-3 py-1.5 text-sm text-zinc-100',
            'hover:border-zinc-500 hover:bg-zinc-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring',
          )}
        >
          {p === 'google' ? <GoogleIcon /> : <GitHubIcon />}
          {LABEL[p]}
        </a>
      ))}
      <div className="flex items-center gap-2 text-[11px] uppercase tracking-wide text-zinc-500">
        <span className="h-px flex-1 bg-zinc-800" />
        or
        <span className="h-px flex-1 bg-zinc-800" />
      </div>
    </div>
  )
}

function GoogleIcon() {
  return (
    <svg viewBox="0 0 24 24" className="size-4" aria-hidden="true">
      <path fill="#4285F4" d="M22.56 12.25c0-.78-.07-1.53-.2-2.25H12v4.26h5.92a5.06 5.06 0 0 1-2.2 3.32v2.76h3.56c2.08-1.92 3.28-4.74 3.28-8.09Z" />
      <path fill="#34A853" d="M12 23c2.97 0 5.46-.98 7.28-2.66l-3.56-2.76c-.98.66-2.23 1.06-3.72 1.06-2.86 0-5.29-1.93-6.16-4.53H2.18v2.84A11 11 0 0 0 12 23Z" />
      <path fill="#FBBC05" d="M5.84 14.11A6.6 6.6 0 0 1 5.5 12c0-.73.13-1.44.34-2.11V7.05H2.18A11 11 0 0 0 1 12c0 1.78.43 3.45 1.18 4.95l3.66-2.84Z" />
      <path fill="#EA4335" d="M12 5.38c1.62 0 3.06.56 4.21 1.64l3.15-3.15A10.96 10.96 0 0 0 12 1 11 11 0 0 0 2.18 7.05l3.66 2.84C6.71 7.31 9.14 5.38 12 5.38Z" />
    </svg>
  )
}

function GitHubIcon() {
  return (
    <svg viewBox="0 0 24 24" className="size-4 fill-current" aria-hidden="true">
      <path d="M12 .5a11.5 11.5 0 0 0-3.64 22.41c.58.1.79-.25.79-.56v-2c-3.2.7-3.88-1.37-3.88-1.37-.52-1.33-1.28-1.69-1.28-1.69-1.04-.71.08-.7.08-.7 1.16.08 1.77 1.19 1.77 1.19 1.03 1.76 2.7 1.25 3.36.96.1-.75.4-1.25.73-1.54-2.55-.29-5.24-1.28-5.24-5.68 0-1.26.45-2.28 1.19-3.09-.12-.29-.52-1.46.11-3.04 0 0 .97-.31 3.17 1.18a11 11 0 0 1 5.77 0c2.2-1.49 3.17-1.18 3.17-1.18.63 1.58.23 2.75.11 3.04.74.81 1.19 1.83 1.19 3.09 0 4.41-2.69 5.38-5.25 5.67.41.36.78 1.06.78 2.14v3.17c0 .31.21.67.8.56A11.5 11.5 0 0 0 12 .5Z" />
    </svg>
  )
}
