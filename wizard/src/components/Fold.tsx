// A fold-out with a real button as its header (aria-expanded, reachable by keyboard).
// The body is not rendered while the fold is closed, so a list with thousands of
// entries stays fast. Tools (all / none) sit beside the button, not inside it.
import { useId, useState, type ReactNode } from 'react'

interface Props {
  title: ReactNode
  /** Said after the title, in the button: the counts are part of its name. */
  status?: ReactNode
  tools?: ReactNode
  icon?: ReactNode
  /** Open when the page first shows. */
  startOpen?: boolean
  /** Open while true (a search found something inside), whatever the person did. */
  forceOpen?: boolean
  /** The page decides whether it is open (a chip elsewhere opens it); then startOpen is not used. */
  open?: boolean
  onOpenChange?: (open: boolean) => void
  className?: string
  children: ReactNode
}

export default function Fold({ title, status, tools, icon, startOpen = false, forceOpen = false, open: controlled, onOpenChange, className = '', children }: Props) {
  const [own, setOwn] = useState(startOpen)
  const open = controlled ?? own
  const setOpen = (v: boolean) => (onOpenChange ? onOpenChange(v) : setOwn(v))
  const bodyId = useId()
  const shown = open || forceOpen
  return (
    <div className={`fold${shown ? ' is-open' : ''} ${className}`.trim()}>
      <div className="fold-head">
        <button type="button" className="fold-btn" aria-expanded={shown} aria-controls={shown ? bodyId : undefined} onClick={() => setOpen(!shown)}>
          <span className="fold-chev" aria-hidden="true" />
          {icon}
          <span className="fold-title">{title}</span>{' '}
          {status && <span className="fold-status">{status}</span>}
        </button>
        {tools && <div className="fold-tools">{tools}</div>}
      </div>
      {shown && (
        <div id={bodyId} className="fold-body">
          {children}
        </div>
      )}
    </div>
  )
}
