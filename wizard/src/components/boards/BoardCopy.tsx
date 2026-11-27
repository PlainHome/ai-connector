// The sentence under a board with its Copy button; the copying itself is the shared hook.
import { useI18n } from '../../i18n.ts'
import { useCopy } from '../useCopy.ts'

interface Props {
  sentence: string
  /** Only the board copied last shows its confirmation. */
  statusShown: boolean
  onCopyTried: () => void
}

export default function BoardCopy({ sentence, statusShown, onCopyTried }: Props) {
  const { t } = useI18n()
  const { state, textRef, copy } = useCopy(sentence, onCopyTried)
  return (
    <div className="board-ask">
      <div className="idea-row">
        <span className="idea-sentence" ref={textRef}>{sentence}</span>
        <button type="button" className="btn small" onClick={() => void copy()} aria-label={t('ui.guide.copy_for', { idea: sentence })}>
          {t('ui.guide.copy')}
        </button>
      </div>
      <span role="status" aria-live="polite" className="field-hint idea-status">
        {statusShown && state === 'copied' && t('ui.guide.copied')}
        {statusShown && state === 'select' && t('ui.guide.press_copy')}
      </span>
    </div>
  )
}
