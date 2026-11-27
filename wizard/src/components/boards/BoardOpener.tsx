// One board on the page and the way to open it large. The board is a picture with its name and
// stays outside any button. A click anywhere on it opens it; for the keyboard and screen readers a
// real button sits beside it (an icon in the corner, named from the catalogue).
import { useState, type ComponentType } from 'react'
import { useI18n } from '../../i18n.ts'
import BoardDialog from './BoardDialog.tsx'
import BoardFrame from './BoardFrame.tsx'

export default function BoardOpener({ Board, caption, label }: { Board: ComponentType; caption: string; label: string }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  // What opened the dialog, remembered here: a click does not always focus a button (Firefox, WKWebView).
  const [opener, setOpener] = useState<HTMLButtonElement | null>(null)
  return (
    <>
      <div className="board-open" onClick={() => setOpen(true)}>
        <BoardFrame label={label}>
          <Board />
        </BoardFrame>
        <button ref={setOpener} type="button" className="board-open-btn" aria-label={t('ui.guide.board_open', { name: caption })}>
          <svg viewBox="0 0 24 24" width="18" height="18" fill="none" stroke="currentColor" strokeWidth="2" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true" focusable="false">
            <path d="M14 4h6v6M10 20H4v-6M20 4l-7 7M4 20l7-7" />
          </svg>
        </button>
      </div>
      {open && (
        <BoardDialog title={caption} returnTo={opener} onClose={() => setOpen(false)}>
          <BoardFrame label={label} maxScale={1.6}>
            <Board />
          </BoardFrame>
        </BoardDialog>
      )}
    </>
  )
}
