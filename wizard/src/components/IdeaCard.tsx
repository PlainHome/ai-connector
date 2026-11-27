// One idea on the page "First prompts": one line with the sentence (a click opens what the
// assistant will probably need from the person), "Copy" on the right that works without
// opening, and an always-visible tag when the idea needs Full helper. When the person's level
// cannot do it yet, the opened line adds a plain note and the way to move up.
import { useId, useState } from 'react'
import type { Idea } from '../api/types.ts'
import { useI18n } from '../i18n.ts'
import { useCopy } from './useCopy.ts'

export type FullWay = 'access' | 'wait' | 'never'

interface Props {
  idea: Idea
  /** The idea needs Full helper and the person does not have it. */
  lacksFull: boolean
  /** How the person can move up: through the access step (only when the engine would open it now), after the steps before it, or not at all (this Home Assistant cannot). */
  way: FullWay
  /** An assistant is connected now: only then the page says what the person's level cannot do. */
  connected: boolean
  onMoveUp: () => void
  busy: boolean
  /** Only the idea copied last shows its confirmation. */
  statusShown: boolean
  onCopyTried: () => void
}

export default function IdeaCard({ idea, lacksFull, way, connected, onMoveUp, busy, statusShown, onCopyTried }: Props) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const moreId = useId()
  const sentence = t(idea.text)
  const { state, textRef, copy } = useCopy(sentence, onCopyTried)

  return (
    <li className="idea-line">
      <div className="idea-row">
        <button type="button" className="idea-toggle" aria-expanded={open} aria-controls={open ? moreId : undefined} onClick={() => setOpen(!open)}>
          <span className="fold-chev" aria-hidden="true" />
          <span className="idea-sentence" ref={textRef}>
            {sentence}
          </span>
          {idea.needs_full && <span className="chip chip-full">{t('ui.guide.needs_full')}</span>}
        </button>
        <button type="button" className="btn small" onClick={() => void copy()} aria-label={t('ui.guide.copy_for', { idea: sentence })}>
          {t('ui.guide.copy')}
        </button>
      </div>
      <span role="status" aria-live="polite" className="field-hint idea-status">
        {statusShown && state === 'copied' && t('ui.guide.copied')}
        {statusShown && state === 'select' && t('ui.guide.press_copy')}
      </span>
      {open && (
        <div id={moreId} className="idea-more">
          <p className="field-hint idea-needs">
            <span className="idea-needs-label">{t('ui.guide.needs_label')}</span> {t(idea.needs)}
          </p>
          {lacksFull && (
            <div className="idea-full">
              <p>
                {t('ui.guide.needs_full_why')}
                {connected && ` ${t('ui.guide.needs_full_now')}`}
              </p>
              {way === 'never' && <p className="field-hint">{t('ui.guide.needs_full_never')}</p>}
              {way === 'wait' && <p className="field-hint">{t('ui.guide.needs_full_wait')}</p>}
              {way === 'access' && (
                <button type="button" className="btn small" onClick={onMoveUp} disabled={busy}>
                  {t('ui.guide.moveup')}
                </button>
              )}
            </div>
          )}
        </div>
      )}
    </li>
  )
}
