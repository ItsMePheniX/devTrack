import type { ReactNode } from 'react'
import { Logo } from '../../ui/Logo'

export function AuthLayout({ title, children, footer }: { title: string; children: ReactNode; footer: ReactNode }) {
  return (
    <div className="flex h-full items-center justify-center p-6">
      <div className="w-full max-w-sm space-y-4">
        <div>
          <Logo className="mb-3 text-base" markClassName="size-6" />
          <h1 className="text-lg font-medium text-zinc-100">{title}</h1>
        </div>
        <div className="rounded-lg border border-zinc-800 bg-zinc-900 p-4">{children}</div>
        <p className="text-center text-xs text-zinc-500">{footer}</p>
      </div>
    </div>
  )
}
