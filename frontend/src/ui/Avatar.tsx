import { useState } from 'react'
import { cn } from '@/lib/utils'

function initials(name: string): string {
  const parts = name.trim().split(/\s+/).filter(Boolean)
  return ((parts[0]?.[0] ?? '?') + (parts.length > 1 ? parts[parts.length - 1][0] : '')).toUpperCase()
}

// The user's picture, or their initials when there is none or it fails to load.
export function Avatar({ name, url, className }: { name: string; url?: string; className?: string }) {
  const [broken, setBroken] = useState<string>()
  const showImage = url && broken !== url
  return (
    <span
      aria-hidden="true"
      className={cn(
        'inline-flex size-7 shrink-0 items-center justify-center overflow-hidden rounded-full bg-primary/20 font-mono text-[11px] text-link',
        className,
      )}
    >
      {showImage ? (
        <img src={url} alt="" referrerPolicy="no-referrer" className="size-full object-cover" onError={() => setBroken(url)} />
      ) : (
        initials(name)
      )}
    </span>
  )
}
