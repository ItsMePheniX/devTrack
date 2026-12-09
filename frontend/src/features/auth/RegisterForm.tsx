import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { register } from '@/api/auth'
import { describeError, isApiError } from '@/api/errors'
import type { AuthResponse } from '@/api/types'
import { Button } from '@/ui/Button'
import { Field, inputClass } from '@/ui/Field'
import { PasswordInput } from '@/ui/PasswordInput'

export function RegisterForm({ onSuccess }: { onSuccess: (res: AuthResponse) => void }) {
  const [fullName, setFullName] = useState('')
  const [email, setEmail] = useState('')
  const [password, setPassword] = useState('')
  const m = useMutation({ mutationFn: register, onSuccess, meta: { silent: true } })
  const fields = isApiError(m.error) ? m.error.fields : {}

  return (
    <form
      className="space-y-3"
      onSubmit={(e) => {
        e.preventDefault()
        m.mutate({ full_name: fullName, email, password })
      }}
    >
      <Field label="Full name" error={fields.full_name}>
        <input className={inputClass} autoComplete="name" autoFocus required
          placeholder="Ada Lovelace" value={fullName} onChange={(e) => setFullName(e.target.value)} />
      </Field>
      <Field label="Email" error={fields.email}>
        <input className={inputClass} type="email" autoComplete="email" required
          placeholder="you@example.com" value={email} onChange={(e) => setEmail(e.target.value)} />
      </Field>
      <Field label="Password" error={fields.password}>
        <PasswordInput autoComplete="new-password" required
          value={password} onChange={(e) => setPassword(e.target.value)} />
      </Field>
      {m.error && Object.keys(fields).length === 0 && (
        <p role="alert" className="text-xs text-red-400">{describeError(m.error)}</p>
      )}
      <Button type="submit" variant="primary" disabled={m.isPending} className="w-full justify-center">
        {m.isPending ? 'Creating account…' : 'Create account'}
      </Button>
    </form>
  )
}
