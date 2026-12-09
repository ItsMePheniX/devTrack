import { KeyCombo } from '@/ui/Kbd'
import { Modal } from '@/ui/Modal'
import type { ShortcutGroup } from './registry'
import { useRegisteredShortcuts } from './useShortcuts'

const GROUPS: ShortcutGroup[] = ['General', 'Navigation', 'Board', 'Reviews']

export function ShortcutSheet({ open, onClose }: { open: boolean; onClose: () => void }) {
  const all = useRegisteredShortcuts()
  return (
    <Modal open={open} onClose={onClose} title="Keyboard shortcuts" wide>
      <div className="grid grid-cols-2 gap-4">
        {GROUPS.map((group) => {
          const items = all.filter((s) => s.group === group)
          if (items.length === 0) return null
          return (
            <section key={group}>
              <h3 className="mb-1 text-xs text-zinc-500">{group}</h3>
              <ul className="space-y-1">
                {items.map((s) => (
                  <li key={s.id} className="flex justify-between gap-3 text-sm">
                    <span>{s.label}</span>
                    <KeyCombo keys={s.keys} />
                  </li>
                ))}
              </ul>
            </section>
          )
        })}
      </div>
    </Modal>
  )
}
