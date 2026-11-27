// "Undo and revoke": what undo does and does not do, a confirmation, then one
// sentence on the outcome. The per-entry result is shown in the journal list
// itself, so nothing is listed twice.
import { useState, type ReactNode } from 'react'
import type { JournalEntry, UndoResult } from '../api/types.ts'
import { useApi } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { isLeftAlone } from '../journal.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'
import Fold from './Fold.tsx'
import { Spinner, Undo } from './Icons.tsx'

interface Props {
  undoable: JournalEntry[]
  onResults: (r: UndoResult[]) => void
  /** Other heading and button texts, and content between heading and explanation (the Connect page). */
  headingKey?: string
  doesKey?: string
  /** One sentence that stays in view; the long explanation is behind "Details". */
  shortKey?: string
  /** A fact about what Undo leaves behind that the person must see before clicking: in view, not in "Details". */
  staysKey?: string
  /** The title of that fold. */
  detailsKey?: string
  /** The ids to undo. Left out only by the Done page, where "undo everything" is the point and an empty list means all. */
  ids?: string[]
  buttonKey?: string
  children?: ReactNode
}

export default function UndoPanel({ undoable, onResults, headingKey = 'ui.done.undo_heading', doesKey = 'ui.done.undo_does', shortKey, staysKey, detailsKey = 'ui.done.undo_details', ids, buttonKey = 'ui.done.undo_button', children }: Props) {
  const { t, tn } = useI18n()
  const client = useApi()
  const call = useCall()
  const [asking, setAsking] = useState(false)
  const [results, setResults] = useState<UndoResult[] | null>(null)
  const failed = results?.filter((r) => !r.ok && !isLeftAlone(r)).length ?? 0
  const kept = results?.filter((r) => isLeftAlone(r)).length ?? 0

  const undoAll = () =>
    call.run(async () => {
      const r = await client.undo(ids ?? [])
      setResults(r.results)
      setAsking(false)
      onResults(r.results)
    })

  const outcome = () => {
    if (failed > 0) return tn('ui.done.undo_some_failed', failed, { n: failed })
    if (kept > 0) return t('ui.done.undo_some_kept')
    return t('ui.done.undo_all_ok')
  }

  return (
    <section className="block undo" aria-labelledby="d-undo">
      <h2 id="d-undo">{t(headingKey)}</h2>
      {children}
      {shortKey && <p>{t(shortKey)}</p>}
      {staysKey && <p>{t(staysKey)}</p>}
      {results && (
        <p className="notice-title" role="status">
          {outcome()}
        </p>
      )}
      {!asking && undoable.length > 0 && (
        <div className="actions start">
          <button type="button" className="btn danger-ghost" onClick={() => setAsking(true)}>
            <Undo />
            {t(buttonKey)}
          </button>
        </div>
      )}
      {undoable.length === 0 && !results && <p className="field-hint">{t('ui.done.undo_nothing')}</p>}
      {asking && (
        <div className="confirm-box" role="group" aria-labelledby="d-undo-q">
          <p className="notice-title" id="d-undo-q">
            {tn('ui.done.undo_confirm', undoable.length, { n: undoable.length })}
          </p>
          <div className="actions start">
            <button type="button" className="btn danger" onClick={() => void undoAll()} disabled={call.busy}>
              {call.busy && <Spinner />}
              {t('ui.done.undo_yes')}
            </button>
            <button type="button" className="btn ghost" onClick={() => setAsking(false)} disabled={call.busy}>
              {t('ui.common.cancel')}
            </button>
          </div>
        </div>
      )}
      <Fold title={t(detailsKey)} className="undo-details">
        <p>{t(doesKey)}</p>
        <p>{t('ui.done.undo_does_not')}</p>
      </Fold>
      <ErrorNotice error={call.error} onRetry={() => void undoAll()} />
    </section>
  )
}
