import { cloneElement, useId, type ReactElement } from 'react'

// Native inputs styled with the shadcn theme tokens (multi-selects stay native).
export const inputClass =
  'w-full rounded-md border border-input bg-transparent px-2.5 py-1.5 text-sm placeholder:text-muted-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring'

// Field labels one form control. The label points at the control with
// htmlFor rather than wrapping it: a wrapping <label> gives the control the
// label's whole text as its accessible name, including any buttons beside
// it (a password field was announced as "Password Show password").
export function Field({ label, error, children }: { label: string; error?: string; children: ReactElement<{ id?: string }> }) {
  const generated = useId()
  const id = children.props.id ?? generated
  return (
    <div className="space-y-1">
      <label htmlFor={id} className="block text-xs text-muted-foreground">
        {label}
      </label>
      {cloneElement(children, { id })}
      {error && <span className="block text-xs text-red-400">{error}</span>}
    </div>
  )
}
