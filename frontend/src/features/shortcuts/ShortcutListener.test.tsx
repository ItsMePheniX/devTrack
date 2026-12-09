import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render } from '@testing-library/react'
import { ShortcutListener } from './ShortcutListener'
import { useShortcuts } from './useShortcuts'

function Harness({ onBoard, onCreate }: { onBoard: () => void; onCreate: () => void }) {
  useShortcuts([
    { id: 'board', keys: 'g b', label: 'Go to board', group: 'Navigation', run: onBoard },
    { id: 'create', keys: 'c', label: 'Create task', group: 'Board', run: onCreate },
  ])
  return (
    <>
      <input aria-label="title" />
      <ShortcutListener />
    </>
  )
}

describe('ShortcutListener', () => {
  it('runs sequences and single keys', () => {
    const onBoard = vi.fn()
    const onCreate = vi.fn()
    render(<Harness onBoard={onBoard} onCreate={onCreate} />)
    fireEvent.keyDown(document.body, { key: 'g' })
    fireEvent.keyDown(document.body, { key: 'b' })
    fireEvent.keyDown(document.body, { key: 'c' })
    expect(onBoard).toHaveBeenCalledOnce()
    expect(onCreate).toHaveBeenCalledOnce()
  })

  it('does not run a single-key shortcut after a broken sequence', () => {
    const onBoard = vi.fn()
    const onCreate = vi.fn()
    render(<Harness onBoard={onBoard} onCreate={onCreate} />)
    fireEvent.keyDown(document.body, { key: 'g' })
    fireEvent.keyDown(document.body, { key: 'c' })
    expect(onBoard).not.toHaveBeenCalled()
    expect(onCreate).not.toHaveBeenCalled()
    fireEvent.keyDown(document.body, { key: 'c' })
    expect(onCreate).toHaveBeenCalledOnce()
  })

  it('runs a lone key after the sequence timeout', () => {
    vi.useFakeTimers()
    try {
      const onCreate = vi.fn()
      render(<Harness onBoard={() => {}} onCreate={onCreate} />)
      fireEvent.keyDown(document.body, { key: 'g' })
      vi.advanceTimersByTime(1100)
      fireEvent.keyDown(document.body, { key: 'c' })
      expect(onCreate).toHaveBeenCalledOnce()
    } finally {
      vi.useRealTimers()
    }
  })

  it('ignores keys typed into inputs', () => {
    const onCreate = vi.fn()
    const { getByLabelText } = render(<Harness onBoard={() => {}} onCreate={onCreate} />)
    fireEvent.keyDown(getByLabelText('title'), { key: 'c' })
    expect(onCreate).not.toHaveBeenCalled()
  })

  it('unregisters on unmount', () => {
    const onCreate = vi.fn()
    const { unmount } = render(<Harness onBoard={() => {}} onCreate={onCreate} />)
    unmount()
    render(<ShortcutListener />)
    fireEvent.keyDown(document.body, { key: 'c' })
    expect(onCreate).not.toHaveBeenCalled()
  })

  it('does nothing when the event was already handled', () => {
    const onCreate = vi.fn()
    render(<Harness onBoard={() => {}} onCreate={onCreate} />)
    const handler = (e: Event) => e.preventDefault()
    document.body.addEventListener('keydown', handler)
    fireEvent.keyDown(document.body, { key: 'c' })
    document.body.removeEventListener('keydown', handler)
    expect(onCreate).not.toHaveBeenCalled()
  })

  it('lets enter and space activate interactive elements', () => {
    const onOpen = vi.fn()
    const onOther = vi.fn()
    function Open() {
      useShortcuts([
        { id: 'open', keys: 'enter', label: 'Open', group: 'Board', run: onOpen },
        { id: 'sp', keys: 'space', label: 'Space', group: 'Board', run: onOther },
      ])
      return (
        <>
          <button>b</button>
          <a href="/x">a</a>
          <div role="button" tabIndex={0}>rb</div>
          <div role="link" tabIndex={0}>rl</div>
          <summary>s</summary>
          <p data-testid="plain">p</p>
          <ShortcutListener />
        </>
      )
    }
    const { getByText, getByTestId } = render(<Open />)
    for (const label of ['b', 'a', 'rb', 'rl', 's']) {
      fireEvent.keyDown(getByText(label), { key: 'Enter' })
      fireEvent.keyDown(getByText(label), { key: ' ' })
    }
    expect(onOpen).not.toHaveBeenCalled()
    expect(onOther).not.toHaveBeenCalled()
    fireEvent.keyDown(getByTestId('plain'), { key: 'Enter' })
    expect(onOpen).toHaveBeenCalledOnce()
  })

  it('ignores keydown events with no key (Chrome autofill)', () => {
    const onBoard = vi.fn()
    const onCreate = vi.fn()
    render(<Harness onBoard={onBoard} onCreate={onCreate} />)
    const ev = new KeyboardEvent('keydown', { bubbles: true })
    Object.defineProperty(ev, 'key', { value: undefined })
    expect(() => document.body.dispatchEvent(ev)).not.toThrow()
    expect(onCreate).not.toHaveBeenCalled()
  })
})
