import {
  Command, CommandEmpty, CommandGroup, CommandInput, CommandItem, CommandList, CommandShortcut,
} from '@/components/ui/command'
import { Dialog, DialogContent, DialogDescription, DialogTitle } from '@/components/ui/dialog'
import { KeyCombo } from '../../ui/Kbd'
import { useRegisteredShortcuts } from '../shortcuts/useShortcuts'

export interface PaletteItem {
  id: string
  label: string
  keys?: string
  run: () => void
}

export function CommandPalette({
  open, onOpenChange, goTo, extraActions = [], mode = 'all',
}: {
  open: boolean
  onOpenChange: (open: boolean) => void
  goTo: PaletteItem[]
  /** Actions with no keyboard shortcut (for example Log out), listed after the registered ones. */
  extraActions?: PaletteItem[]
  mode?: 'all' | 'projects'
}) {
  const shortcuts = useRegisteredShortcuts().filter((s) => s.palette !== false)
  const actions: PaletteItem[] = [...shortcuts.filter((s) => s.group !== 'Navigation'), ...extraActions]
  const navigation: PaletteItem[] = [...shortcuts.filter((s) => s.group === 'Navigation'), ...goTo]

  // Close first, then run on the next tick. The palette's exit animation may briefly overlap the
  // action's own dialog; that is safe, and the action's dialog gets focus once it mounts.
  const select = (run: () => void) => {
    onOpenChange(false)
    window.setTimeout(run, 0)
  }

  const item = (s: PaletteItem) => (
    <CommandItem key={s.id} value={s.label} onSelect={() => select(s.run)}>
      <span>{s.label}</span>
      {s.keys && (
        <CommandShortcut>
          <KeyCombo keys={s.keys} />
        </CommandShortcut>
      )}
    </CommandItem>
  )

  // Composed from Dialog + DialogContent rather than the generated CommandDialog, which renders
  // its title outside DialogContent and makes Radix warn about a missing DialogTitle.
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent showCloseButton={false} className="top-1/3 translate-y-0 overflow-hidden rounded-xl! p-0">
        <DialogTitle className="sr-only">Command palette</DialogTitle>
        <DialogDescription className="sr-only">Run a command or go to a page</DialogDescription>
        <Command vimBindings={false}>
          <CommandInput placeholder={mode === 'projects' ? 'Switch project…' : 'Type a command or search'} />
          <CommandList>
            <CommandEmpty>No matching commands</CommandEmpty>
            {mode === 'projects' ? (
              <CommandGroup heading="Projects">{goTo.map(item)}</CommandGroup>
            ) : (
              <>
            {actions.length > 0 && <CommandGroup heading="Actions">{actions.map(item)}</CommandGroup>}
            <CommandGroup heading="Go to">{navigation.map(item)}</CommandGroup>
              </>
            )}
          </CommandList>
        </Command>
      </DialogContent>
    </Dialog>
  )
}
