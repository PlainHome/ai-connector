// The one list of what the program changed, each entry with its state: kept,
// undone, not undone (with the reason), or the time it was made.
import type { JournalEntry, UndoResult } from '../api/types.ts'
import { useI18n } from '../i18n.ts'
import { isKept, isLeftAlone } from '../journal.ts'
import ExposeNames from './ExposeNames.tsx'
import { Shield } from './Icons.tsx'
import { ChangeMark } from './Marks.tsx'
import RowDetails from './RowDetails.tsx'
import { plainParams } from '../rowparams.ts'

/** Rows that follow the working folder say so, instead of "Undone" (deleted with it, or an earlier one). */
const NOTE_LABELS: Record<string, string> = {
  'engine.note.deleted_with_folder': 'ui.done.deleted',
  'engine.note.folder_again': 'ui.done.replaced_later',
}

interface Props {
  entries: JournalEntry[]
  results: Map<string, UndoResult>
}

export default function JournalList({ entries, results }: Props) {
  const { t, tn, has, lang } = useI18n()
  const time = (iso: string) => {
    const d = new Date(iso)
    return Number.isNaN(d.getTime()) ? '' : new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(d)
  }
  const row = (e: JournalEntry) => {
    const r = results.get(e.id)
    const notUndone = !e.undone && r && !r.ok
    const note = r && isLeftAlone(r)
    const plain = plainParams(e.params)
    // the record of a deletion is a change like any other, not a kept thing
    const kept = isKept(e) && e.kind !== 'workdir_deleted'
    const label = e.undone ? NOTE_LABELS[e.params?.undo_note ?? ''] : undefined
    return (
      <li key={e.id} className={e.undone ? 'is-undone' : kept ? 'is-kept' : notUndone ? (note ? 'is-note' : 'is-failed') : undefined}>
        {kept ? <Shield className="journal-kept" /> : <ChangeMark state={e.undone ? 'undone' : notUndone && !note ? 'failed' : 'ok'} />}
        <span className="journal-text">
          <span className="journal-sentence">{t(e.text, plain.params)}</span>
          {e.kind === 'expose' && <ExposeNames params={e.params} />}
          {/* Reasons and notes are engine texts that use the entry's own params ({file}, {address}…). */}
          {notUndone && r?.error && (
            <span className={note ? 'undo-note' : 'plan-error'}>{has(r.error) ? t(r.error, plain.params) : t('ui.plan.error_unknown')}</span>
          )}
          {e.params?.undo_note && (
            <span className="undo-note">{has(e.params.undo_note) ? t(e.params.undo_note, plain.params) : t('ui.plan.error_unknown')}</span>
          )}
          <RowDetails places={plain.places} />
        </span>
        <span className="journal-meta">
          {e.undone ? (
            t(label ?? 'ui.done.undone')
          ) : kept ? (
            t('ui.done.kept')
          ) : notUndone ? (
            t('ui.done.not_undone')
          ) : (
            <time dateTime={e.time}>{time(e.time)}</time>
          )}
        </span>
      </li>
    )
  }
  // What is in place now comes first. Rows that were undone (an earlier round) are folded below, closed.
  const inPlace = entries.filter((e) => !e.undone)
  const undone = entries.filter((e) => e.undone)
  return (
    <>
      {inPlace.length > 0 && <ol className="journal">{inPlace.map(row)}</ol>}
      {undone.length > 0 && (
        <details className="journal-undone">
          <summary>{tn('ui.done.undone_earlier', undone.length, { count: undone.length })}</summary>
          <ol className="journal">{undone.map(row)}</ol>
        </details>
      )}
    </>
  )
}
