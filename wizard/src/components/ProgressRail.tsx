// Where the user is: a vertical rail on wide screens, a folded summary on narrow
// ones. Status is carried by shape and words, never by colour alone.
import { useContext, useEffect } from 'react'
import type { StepId, StepStatus } from '../api/types.ts'
import { countedSteps, type IdeaView, installIsExtra, NavErrorContext, useGuide, useWizard, visibleSteps } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'
import { Alert, Check } from './Icons.tsx'

function Node({ status }: { status: StepStatus }) {
  return (
    <span className={`node node-${status}`} aria-hidden="true">
      {status === 'done' && <Check />}
      {status === 'blocked' && <Alert />}
    </span>
  )
}

function Steps({ idPrefix }: { idPrefix: string }) {
  const { t } = useI18n()
  const { state, catalog, go } = useWizard()
  const nav = useCall()
  const guide = useGuide()
  // A refused click is shown in the main column, not inside the narrow rail.
  const report = useContext(NavErrorContext)
  useEffect(() => {
    if (nav.error) report(nav.error)
  }, [nav.error, report])
  const shown = visibleSteps(catalog)
  // The first step that is not finished, with everything before it finished
  // (the optional install step does not hold anything up): where a person was
  // before a side trip to the install step.
  const frontier = shown.find((s) => s.id !== 'install' && s.id !== 'welcome' && !finished(state.steps[s.id]))?.id
  // A step is a link only when the engine would open it now (state.can_visit,
  // computed by the rule Goto uses), and it is the install step, or done,
  // skipped, or the next one to do. Anything else is plain text.
  // While an idea page shows, the step the engine is at is shown as plain text (nothing is current
  // but the idea page) and clicking it simply closes the page.
  const canVisit = (id: StepId, s: StepStatus) =>
    id === state.current
      ? guide.view !== null
      : (state.can_visit ?? []).includes(id) && (id === 'install' || s === 'done' || s === 'skipped' || id === frontier)
  return (
    <>
      <ol className="rail-list">
        {shown.map((step) => {
          const raw = state.steps[step.id] ?? 'todo'
          // Behind an idea page the step the engine is at is not "now": it shows as still to do.
          const status = guide.view && step.id === state.current && (raw === 'active' || (step.id === 'done' && raw === 'done')) ? 'todo' : raw
          const current = step.id === state.current && guide.view === null
          const extra = step.id === 'install' && installIsExtra(state)
          const label = (
            <>
              <Node status={current && status !== 'blocked' ? 'active' : extra ? 'todo' : status} />
              <span className="rail-text">
                <span className="rail-title">{t(step.title)}</span>
                {extra && <span className="rail-status">{t('ui.rail.optional')}</span>}
                {!extra && status !== 'todo' && !current && (
                  <span className={status === 'done' ? 'sr-only' : `rail-status rail-status-${status}`}>{t(`ui.status.${status}`)}</span>
                )}
                {current && <span className="sr-only">{t('ui.status.current')}</span>}
              </span>
            </>
          )
          return (
            <li key={step.id} id={`${idPrefix}-${step.id}`} className={`rail-item${current ? ' is-current' : ''} is-${extra ? 'todo' : status}${extra ? ' is-extra' : ''}`} aria-current={current ? 'step' : undefined}>
              {canVisit(step.id, status) ? (
                <button type="button" className="rail-link" onClick={() => {
                    guide.close()
                    if (step.id !== state.current) void nav.run(() => go(step.id))
                  }} disabled={nav.busy}>
                  {label}
                </button>
              ) : (
                <span className="rail-link">{label}</span>
              )}
            </li>
          )
        })}
      </ol>
      <h2 className="rail-heading" id={`${idPrefix}-ideas`}>
        {t('ui.guide.rail_heading')}
      </h2>
      <ul className="rail-ideas" aria-labelledby={`${idPrefix}-ideas`}>
        {IDEA_VIEWS.map((v) => (
          <li key={v} className={`rail-idea${guide.view === v ? ' is-current' : ''}`}>
            <button type="button" className="rail-idea-link" aria-current={guide.view === v ? 'page' : undefined} onClick={() => guide.open(v)}>
              {t(`ui.guide.${v}_title`)}
            </button>
          </li>
        ))}
      </ul>
    </>
  )
}

const IDEA_VIEWS: IdeaView[] = ['prompts', 'boards']

const finished = (s: StepStatus | undefined) => s === 'done' || s === 'skipped'

export function ProgressRail() {
  const { t } = useI18n()
  return (
    <nav className="rail" aria-label={t('ui.common.progress_label')}>
      <Steps idPrefix="rail" />
    </nav>
  )
}

export function CompactProgress() {
  const { t } = useI18n()
  const { state, catalog } = useWizard()
  const guide = useGuide()
  const shown = countedSteps(catalog, state)
  const total = shown.length
  // An idea page is not a step: then no step is the current one.
  const index = guide.view ? -1 : shown.findIndex((s) => s.id === state.current)
  const title = shown[index]?.title
  // A step this wizard does not know is not "step 0": say what the page itself says.
  const label = guide.view ? t(`ui.guide.${guide.view}_title`) : title ? t('ui.common.step_of', { n: index + 1, total, title: t(title) }) : t('ui.unknown.heading')
  return (
    <details className="compact-progress">
      <summary>
        <span className="compact-label">{label}</span>
        <span className="segments" aria-hidden="true">
          {shown.map((s, i) => (
            <span key={s.id} className={`segment${i < index ? ' is-past' : ''}${i === index ? ' is-now' : ''}`} />
          ))}
        </span>
      </summary>
      <nav aria-label={t('ui.common.progress_label')}>
        <Steps idPrefix="compact" />
      </nav>
    </details>
  )
}
