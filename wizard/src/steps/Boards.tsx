// "Dashboard ideas": five pictures of what a dashboard can look like, each with the sentence to
// paste into an assistant. The boards are drawn here with made-up data; they are ideas, not
// promises. It stands in place of the current step.
import { useEffect, useRef, useState, type ComponentType } from 'react'
import BoardCopy from '../components/boards/BoardCopy.tsx'
import BoardOpener from '../components/boards/BoardOpener.tsx'
import '../components/boards/boards.css'
import ControlRoom from '../components/boards/ControlRoom.tsx'
import FloorPlan from '../components/boards/FloorPlan.tsx'
import Graphite from '../components/boards/Graphite.tsx'
import Paper from '../components/boards/Paper.tsx'
import Sunset from '../components/boards/Sunset.tsx'
import { useGuide } from '../context.ts'
import { useI18n } from '../i18n.ts'

const BOARDS: { id: string; Board: ComponentType }[] = [
  { id: 'a', Board: Graphite },
  { id: 'b', Board: Sunset },
  { id: 'c', Board: FloorPlan },
  { id: 'd', Board: Paper },
  { id: 'e', Board: ControlRoom },
]

export default function Boards() {
  const { t } = useI18n()
  const guide = useGuide()
  const h1 = useRef<HTMLHeadingElement>(null)
  const [lastCopied, setLastCopied] = useState<string | null>(null)
  useEffect(() => {
    h1.current?.focus()
  }, [])
  return (
    <section className="step guide step-boards" aria-labelledby="step-title">
      <header className="step-head">
        <h1 id="step-title" ref={h1} tabIndex={-1}>
          {t('ui.guide.boards_title')}
        </h1>
        <div className="lead">
          <p>{t('ui.guide.boards_intro')}</p>
        </div>
      </header>
      <div className="step-body">
        {BOARDS.map(({ id, Board }) => (
          <section key={id} className="block board-block" aria-labelledby={`bd-${id}`}>
            <h2 id={`bd-${id}`}>{t(`ui.guide.board.${id}.caption`)}</h2>
            <BoardOpener Board={Board} caption={t(`ui.guide.board.${id}.caption`)} label={t(`ui.guide.board.${id}.label`)} />
            <BoardCopy sentence={t(`ui.guide.board.${id}.ask`)} statusShown={lastCopied === id} onCopyTried={() => setLastCopied(id)} />
          </section>
        ))}
      </div>
      <nav className="step-nav" aria-label={t('ui.common.nav_label')}>
        <button type="button" className="btn ghost" onClick={guide.close}>
          {t('ui.guide.back_steps')}
        </button>
        <span />
      </nav>
    </section>
  )
}
