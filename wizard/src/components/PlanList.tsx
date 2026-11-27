// The changes the engine will make, then the ones it made. The same list is
// shown before and after, so the user sees each promise kept or broken. One
// mark per row carries the state; the engine's sentence carries the action.
import type { AppliedChange, Change } from '../api/types.ts'
import { rowState } from '../connect.ts'
import { useI18n } from '../i18n.ts'
import { Check, Cross, Spinner } from './Icons.tsx'
import ExposeNames from './ExposeNames.tsx'
import { ChangeMark } from './Marks.tsx'
import RowDetails from './RowDetails.tsx'
import { plainParams } from '../rowparams.ts'

interface Props {
  changes: Change[]
  results?: (AppliedChange | undefined)[]
  running?: boolean
}

export default function PlanList({ changes, results, running }: Props) {
  const { t, has } = useI18n()
  return (
    <ol className="plan">
      {changes.map((c, i) => {
        const r = results?.[i]
        const state = rowState(r, !!running)
        const plain = plainParams(r ? r.params : c.params)
        return (
          <li key={`${c.kind}-${c.target}-${i}`} className={`plan-row is-${state}`}>
            <ChangeMark state={state === 'skipped' ? 'undone' : state} />
            <div className="plan-text">
              {/* After apply the row carries the engine's done sentence (past tense). */}
              <p>{r ? t(r.text, plain.params) : t(c.text, plain.params)}</p>
              {!r && c.kind === 'config_file' && c.params?.assistant_id === 'codex' && <p>{t('ui.assistant.codex.logout_note')}</p>}
              {c.kind === 'expose' && <ExposeNames params={r?.params ?? c.params} />}
              {state === 'failed' && r?.error && (
                <p className="plan-error">{has(r.error) ? t(r.error, plainParams(c.params).params) : t('ui.plan.error_unknown')}</p>
              )}
              {r?.params?.undo_note && has(r.params.undo_note) && <p className="undo-note">{t(r.params.undo_note, plain.params)}</p>}
              <RowDetails places={plain.places} />
            </div>
            <span className={`plan-state plan-state-${state}`}>
              {state === 'ok' && <Check />}
              {state === 'failed' && <Cross />}
              {state === 'running' && <Spinner />}
              <span className={state === 'planned' ? 'sr-only' : undefined}>{t(`ui.plan.state.${state}`)}</span>
            </span>
          </li>
        )
      })}
    </ol>
  )
}
