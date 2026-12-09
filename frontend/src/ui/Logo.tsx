import { cn } from '@/lib/utils'

// The devTrack mark: two tasks (outlined) feed into one ready task (blue),
// the same idea as the "ready set" on the Graph screen. Drawn without a tile
// so it sits on any background; public/favicon.svg is the tiled version.
export function LogoMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 48 48" aria-hidden="true" className={cn('size-4 shrink-0', className)}>
      {/* Edges start at the outlined nodes' rim, so the hollow centers stay empty. */}
      <path d="M19.5 17.5 L34 24 M19.5 30.5 L34 24" className="stroke-zinc-500" strokeWidth="3" strokeLinecap="round" />
      <circle cx="14" cy="15" r="4.5" fill="none" className="stroke-zinc-200" strokeWidth="3" />
      <circle cx="14" cy="33" r="4.5" fill="none" className="stroke-zinc-200" strokeWidth="3" />
      <circle cx="34" cy="24" r="7" fill="var(--primary)" />
    </svg>
  )
}

// Mark plus the "devTrack" wordmark in the monospace face used for task keys.
export function Logo({ className, markClassName }: { className?: string; markClassName?: string }) {
  return (
    <span className={cn('inline-flex items-center gap-2 font-mono', className)}>
      <LogoMark className={markClassName} />
      <span>
        <span className="text-zinc-500">dev</span>
        <span className="text-zinc-100">Track</span>
      </span>
    </span>
  )
}
