import { useEffect, useState, type FormEvent, type ReactNode } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { Link, useNavigate } from '@tanstack/react-router'
import { toast } from 'sonner'
import { oauthProviders, type OAuthProvider } from '@/api/auth'
import { describeError, isApiError } from '@/api/errors'
import { qk } from '@/api/keys'
import { changePassword, getProfile, linkIdentity, logoutAll, updateProfile } from '@/api/profile'
import { clearToken } from '@/api/token'
import { TASK_STATUSES, type MeResponse, type Profile } from '@/api/types'
import { Async } from '@/ui/Async'
import { Avatar } from '@/ui/Avatar'
import { Button } from '@/ui/Button'
import { Field, inputClass } from '@/ui/Field'
import { PasswordInput } from '@/ui/PasswordInput'
import { oauthErrorMessage } from '../auth/OAuthButtons'
import { STATUS_LABEL } from '../board/state'

const PROVIDER_NAME: Record<OAuthProvider, string> = { google: 'Google', github: 'GitHub' }

const LINK_ERRORS: Record<string, string> = {
  identity_taken: 'That account is already linked to another devTrack user.',
  already_linked: 'You already have a login from this provider linked.',
}

// linked / oauthError come from the redirect after linking Google or GitHub.
export function ProfilePage({ linked, oauthError }: { linked?: string; oauthError?: string }) {
  const profile = useQuery({ queryKey: qk.profile, queryFn: getProfile })
  const navigate = useNavigate()

  // Report the link result once, then drop it from the URL so a reload doesn't repeat it.
  useEffect(() => {
    if (!linked && !oauthError) return
    if (linked) toast.success(`${PROVIDER_NAME[linked as OAuthProvider] ?? 'Account'} linked`)
    if (oauthError) toast.error(LINK_ERRORS[oauthError] ?? oauthErrorMessage(oauthError))
    void navigate({ to: '/profile', search: {}, replace: true })
  }, [linked, oauthError, navigate])

  return (
    <div className="mx-auto max-w-2xl space-y-6 p-6 text-sm">
      <Async query={profile}>
        {(p) => (
          <>
            <ProfileHeader profile={p} />
            <Section title="Profile" hint="How teammates see you on cards and reviews.">
              <EditProfile profile={p} />
            </Section>
            <Section
              title="Password"
              hint={p.has_password ? 'Changing it logs out your other devices.' : 'You sign in with Google or GitHub. Set a password to also log in with your email.'}
            >
              <PasswordForm key={String(p.has_password)} hasPassword={p.has_password} />
            </Section>
            <Section title="Linked logins" hint="Sign in with any of these instead of your password.">
              <LinkedLogins profile={p} />
            </Section>
            <Section title="Workspaces" hint="Tasks assigned to you, by status.">
              <Workspaces profile={p} />
            </Section>
            <Section title="Sessions">
              <Sessions count={p.active_sessions} />
            </Section>
          </>
        )}
      </Async>
    </div>
  )
}

function Section({ title, hint, children }: { title: string; hint?: string; children: ReactNode }) {
  return (
    <section aria-label={title} className="space-y-3 rounded-lg border border-zinc-800 bg-zinc-900 p-4">
      <div>
        <h2 className="text-sm font-medium text-zinc-100">{title}</h2>
        {hint && <p className="text-xs text-zinc-500">{hint}</p>}
      </div>
      {children}
    </section>
  )
}

function ProfileHeader({ profile }: { profile: Profile }) {
  const { user } = profile
  return (
    <div className="flex items-center gap-4">
      <Avatar name={user.full_name} url={user.avatar_url} className="size-14 text-base" />
      <div className="min-w-0">
        <h1 className="truncate text-lg font-medium text-zinc-100">{user.full_name}</h1>
        <p className="truncate font-mono text-xs text-zinc-500">{user.email}</p>
        <p className="text-xs text-zinc-500">Joined {new Date(user.created_at).toLocaleDateString()}</p>
      </div>
    </div>
  )
}

function EditProfile({ profile }: { profile: Profile }) {
  const qc = useQueryClient()
  const [name, setName] = useState(profile.user.full_name)
  const [avatar, setAvatar] = useState(profile.user.avatar_url ?? '')
  const m = useMutation({
    mutationFn: updateProfile,
    meta: { silent: true },
    onSuccess: (user) => {
      // The header avatar and name read /me; keep it in step without a refetch.
      qc.setQueryData<MeResponse>(qk.me, (old) => (old ? { ...old, user } : old))
      void qc.invalidateQueries({ queryKey: qk.profile })
      toast.success('Profile saved')
    },
  })
  const fields = isApiError(m.error) ? m.error.fields : {}
  const dirty = name !== profile.user.full_name || avatar !== (profile.user.avatar_url ?? '')
  const submit = (e: FormEvent) => {
    e.preventDefault()
    m.mutate({ full_name: name, avatar_url: avatar })
  }
  return (
    <form className="space-y-3" onSubmit={submit}>
      <Field label="Display name" error={fields.full_name}>
        <input className={inputClass} required maxLength={100} autoComplete="name" value={name} onChange={(e) => setName(e.target.value)} />
      </Field>
      <Field label="Avatar URL" error={fields.avatar_url}>
        <input className={inputClass} type="url" placeholder="https://… (leave empty for initials)" value={avatar}
          onChange={(e) => setAvatar(e.target.value)} />
      </Field>
      <p className="text-xs text-zinc-500">Email: <span className="font-mono">{profile.user.email}</span> (can't be changed)</p>
      {m.error && Object.keys(fields).length === 0 && <p role="alert" className="text-xs text-red-400">{describeError(m.error)}</p>}
      <Button type="submit" variant="primary" disabled={!dirty || m.isPending}>{m.isPending ? 'Saving…' : 'Save profile'}</Button>
    </form>
  )
}

function PasswordForm({ hasPassword }: { hasPassword: boolean }) {
  const qc = useQueryClient()
  const [current, setCurrent] = useState('')
  const [next, setNext] = useState('')
  const [confirm, setConfirm] = useState('')
  const [mismatch, setMismatch] = useState(false)
  const m = useMutation({
    mutationFn: changePassword,
    meta: { silent: true },
    onSuccess: () => {
      setCurrent('')
      setNext('')
      setConfirm('')
      void qc.invalidateQueries({ queryKey: qk.profile })
      toast.success(hasPassword ? 'Password changed. Your other devices were logged out.' : 'Password set')
    },
  })
  const fields = isApiError(m.error) ? m.error.fields : {}
  const submit = (e: FormEvent) => {
    e.preventDefault()
    if (next !== confirm) {
      setMismatch(true)
      return
    }
    m.mutate(hasPassword ? { current_password: current, new_password: next } : { new_password: next })
  }
  return (
    <form className="space-y-3" onSubmit={submit}>
      {hasPassword && (
        <Field label="Current password" error={fields.current_password}>
          <PasswordInput autoComplete="current-password" required value={current} onChange={(e) => setCurrent(e.target.value)} />
        </Field>
      )}
      <Field label="New password" error={fields.new_password}>
        <PasswordInput autoComplete="new-password" required minLength={8} value={next} onChange={(e) => { setNext(e.target.value); setMismatch(false) }} />
      </Field>
      <Field label="Confirm new password" error={mismatch ? "Passwords don't match" : undefined}>
        <PasswordInput autoComplete="new-password" required value={confirm} onChange={(e) => { setConfirm(e.target.value); setMismatch(false) }} />
      </Field>
      {m.error && Object.keys(fields).length === 0 && <p role="alert" className="text-xs text-red-400">{describeError(m.error)}</p>}
      <Button type="submit" variant="primary" disabled={m.isPending}>
        {m.isPending ? 'Saving…' : hasPassword ? 'Change password' : 'Set password'}
      </Button>
    </form>
  )
}

function LinkedLogins({ profile }: { profile: Profile }) {
  const configured = useQuery({ queryKey: qk.authProviders, queryFn: oauthProviders, staleTime: Infinity })
  const link = useMutation({
    mutationFn: linkIdentity,
    // Full-page trip to the provider; it comes back to /profile?linked=...
    onSuccess: ({ url }) => window.location.assign(url),
  })
  const available = configured.data?.providers ?? []
  return (
    <ul className="divide-y divide-zinc-800">
      {(['google', 'github'] as const).map((p) => {
        const id = profile.identities.find((i) => i.provider === p)
        return (
          <li key={p} className="flex items-center justify-between gap-3 py-2">
            <div className="min-w-0">
              <p className="text-zinc-100">{PROVIDER_NAME[p]}</p>
              <p className="truncate text-xs text-zinc-500">
                {id
                  ? `Linked${id.email ? ` as ${id.email}` : ''} on ${new Date(id.linked_at).toLocaleDateString()}`
                  : available.includes(p)
                    ? 'Not linked'
                    : 'Not set up on this server'}
              </p>
            </div>
            {!id && available.includes(p) && (
              <Button onClick={() => link.mutate(p)} disabled={link.isPending}>Link {PROVIDER_NAME[p]}</Button>
            )}
          </li>
        )
      })}
    </ul>
  )
}

function Workspaces({ profile }: { profile: Profile }) {
  if (profile.workspaces.length === 0) return <p className="text-xs text-zinc-500">You're not in any workspace yet.</p>
  return (
    <table className="w-full text-left text-xs">
      <thead className="text-zinc-500">
        <tr>
          <th className="py-1 font-normal">Workspace</th>
          <th className="py-1 font-normal">Role</th>
          {TASK_STATUSES.map((s) => (
            <th key={s} className="py-1 text-right font-normal">{STATUS_LABEL[s]}</th>
          ))}
        </tr>
      </thead>
      <tbody className="divide-y divide-zinc-800">
        {profile.workspaces.map((w) => (
          <tr key={w.slug}>
            <td className="py-1.5">
              <Link to="/w/$slug" params={{ slug: w.slug }} className="text-link hover:underline">{w.name}</Link>
            </td>
            <td className="py-1.5 capitalize text-zinc-400">{w.role}</td>
            {TASK_STATUSES.map((s) => (
              <td key={s} className="py-1.5 text-right font-mono tabular-nums text-zinc-300">{w.assigned[s] ?? 0}</td>
            ))}
          </tr>
        ))}
      </tbody>
    </table>
  )
}

function Sessions({ count }: { count: number }) {
  const qc = useQueryClient()
  const navigate = useNavigate()
  const m = useMutation({
    mutationFn: logoutAll,
    onSuccess: () => {
      clearToken()
      void navigate({ to: '/login' }).then(() => qc.clear())
    },
  })
  return (
    <div className="flex items-center justify-between gap-3">
      <p className="text-zinc-300">
        Signed in on {count} {count === 1 ? 'device' : 'devices'}, including this one.
      </p>
      <Button
        variant="danger"
        disabled={m.isPending}
        onClick={() => {
          if (window.confirm('Log out of every device, including this one?')) m.mutate()
        }}
      >
        Log out everywhere
      </Button>
    </div>
  )
}
