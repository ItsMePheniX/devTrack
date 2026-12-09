import type { ComponentProps } from 'react'
import { Button as ShadcnButton } from '@/components/ui/button'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'

const VARIANT = {
  primary: 'default',
  secondary: 'outline',
  ghost: 'ghost',
  danger: 'destructive',
} as const

// App-level names for shadcn's variants, so features don't depend on shadcn's API.
export function Button({
  variant = 'secondary',
  type = 'button',
  ...props
}: Omit<ComponentProps<typeof ShadcnButton>, 'variant'> & { variant?: Variant }) {
  return <ShadcnButton type={type} variant={VARIANT[variant]} size="sm" {...props} />
}
