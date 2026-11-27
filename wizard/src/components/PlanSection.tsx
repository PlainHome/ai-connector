// Connect, second part: the list of changes before, during and after apply,
// with the explicit "Make these changes" click in between.
import type { AppliedChange, Change } from '../api/types.ts'
import { summary } from '../connect.ts'
import { useI18n } from '../i18n.ts'
import { Info } from './Icons.tsx'
import PlanList from './PlanList.tsx'

export type Phase = 'choose' | 'planned' | 'applying' | 'applied'

interface Props {
  phase: Exclude<Phase, 'choose'>
  plan: Change[]
  results: (AppliedChange | undefined)[]
  outcome: AppliedChange[] | null
  planChanged: boolean
  busy: boolean
  onApply: () => void
  onChangeChoices: () => void
}

const HEADINGS = { planned: 'ui.connect.plan_heading', applying: 'ui.connect.applying_heading', applied: 'ui.connect.applied_heading' }

export default function PlanSection({ phase, plan, results, outcome, planChanged, busy, onApply, onChangeChoices }: Props) {
  const { t, tn } = useI18n()
  const done = results.filter(Boolean).length
  const sum = outcome ? summary(outcome) : null
  return (
    <section className="block" aria-labelledby="c-plan">
      <h2 id="c-plan">{t(HEADINGS[phase])}</h2>
      {phase === 'planned' && planChanged && (
        <div className="notice notice-warn" role="alert">
          <Info className="notice-icon" />
          <p className="notice-title">{t('ui.connect.plan_changed')}</p>
        </div>
      )}
      {phase === 'planned' && <p>{t(plan.length ? 'ui.connect.plan_intro' : 'ui.connect.plan_empty')}</p>}
      <div role="status" aria-live="polite" className="status-line">
        {phase === 'applying' && tn('ui.connect.progress', plan.length, { n: done, total: plan.length })}
        {phase === 'applied' && sum &&
          (sum.failed + sum.skipped === 0 ? t('ui.connect.applied_ok') : tn('ui.connect.applied_stopped', sum.total, { made: sum.made, total: sum.total }))}
      </div>
      <PlanList changes={plan} results={results} running={phase === 'applying'} />
      {phase === 'planned' && (
        <div className="actions">
          <button type="button" className="btn ghost" onClick={onChangeChoices} disabled={busy}>
            {t('ui.connect.change_choices')}
          </button>
          <button type="button" className="btn primary" onClick={onApply} disabled={busy}>
            {t('ui.connect.apply')}
          </button>
        </div>
      )}
    </section>
  )
}
