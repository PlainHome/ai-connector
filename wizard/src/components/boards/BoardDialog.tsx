// One board opened large over the window. Like the "what this program sends and stores" dialog:
// focus moves in, Tab stays inside, Escape or Close ends it, and focus returns to the board's button.
// The rest of the window is made inert while it is open (the dialog sits outside it, in the page's body),
// so a screen reader in browse mode cannot leave the dialog either.
import { useEffect, useRef, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { useI18n } from '../../i18n.ts'
import { focusables } from '../../promise.ts'
import { Cross } from '../Icons.tsx'

export default function BoardDialog({ title, onClose, returnTo, children }: { title: string; onClose: () => void; returnTo: HTMLElement | null; children: ReactNode }) {
  const { t } = useI18n()
  const panel = useRef<HTMLDivElement>(null)
  const heading = useRef<HTMLHeadingElement>(null)
  const anchor = useRef<HTMLSpanElement>(null)

  // Declared before the focus effect: on closing, the window is live again before focus goes back to it.
  useEffect(() => {
    const app = anchor.current?.closest('.app') ?? null
    app?.setAttribute('inert', '')
    return () => app?.removeAttribute('inert')
  }, [])

  useEffect(() => {
    heading.current?.focus()
    return () => {
      if (returnTo && returnTo.isConnected) returnTo.focus()
    }
  }, [returnTo])

  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
        return
      }
      if (e.key !== 'Tab' || !panel.current) return
      const items = focusables(panel.current)
      if (items.length === 0) return
      const first = items[0]
      const last = items[items.length - 1]
      const at = document.activeElement
      const inside = at instanceof Node && panel.current.contains(at)
      if (!inside) {
        e.preventDefault()
        ;(e.shiftKey ? last : first).focus()
      } else if (e.shiftKey && (at === first || at === heading.current || at === panel.current)) {
        e.preventDefault()
        last.focus()
      } else if (!e.shiftKey && (at === last || at === panel.current)) {
        e.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [onClose])

  const dialog = (
    <div className="board-overlay">
      <div ref={panel} className="board-panel" role="dialog" aria-modal="true" aria-labelledby="board-dialog-title" tabIndex={-1}>
        <header className="board-panel-head">
          <h2 id="board-dialog-title" tabIndex={-1} ref={heading}>
            {title}
          </h2>
          <button type="button" className="btn small" onClick={onClose} aria-label={t('ui.guide.board_close_label')}>
            <Cross aria-hidden="true" />
            {t('ui.guide.board_close')}
          </button>
        </header>
        <div className="board-panel-body">{children}</div>
      </div>
    </div>
  )
  return (
    <>
      <span ref={anchor} hidden />
      {createPortal(dialog, document.body)}
    </>
  )
}
