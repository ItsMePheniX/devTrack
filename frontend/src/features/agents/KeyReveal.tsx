import { useState } from 'react'
import { Button } from '../../ui/Button'

// The API returns an agent key exactly once; this is the only chance to copy it.
export function KeyReveal({ name, apiKey, note, onDone }: { name: string; apiKey: string; note: string; onDone: () => void }) {
  const [state, setState] = useState<'idle' | 'copied' | 'failed'>('idle')
  const copy = () => {
    if (!navigator.clipboard?.writeText) {
      setState('failed')
      return
    }
    navigator.clipboard.writeText(apiKey).then(
      () => setState('copied'),
      () => setState('failed'),
    )
  }
  return (
    <div role="status" className="space-y-2 rounded-lg border border-amber-900 bg-amber-950/40 p-3 text-sm">
      <p className="text-amber-200">API key for {name}</p>
      <code data-testid="api-key" className="block select-all break-all rounded bg-zinc-950 p-2 font-mono text-xs text-zinc-100">{apiKey}</code>
      <p className="text-xs text-amber-300/80">{note}</p>
      {state === 'failed' && <p className="text-xs text-red-400">Couldn't copy. Select the key and copy it yourself.</p>}
      <div className="flex gap-2">
        <Button onClick={copy}>{state === 'copied' ? 'Copied' : 'Copy key'}</Button>
        <Button variant="ghost" onClick={onDone}>Done</Button>
      </div>
    </div>
  )
}
