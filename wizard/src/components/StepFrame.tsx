// The frame every step shares: one h1 that takes focus when the step appears,
// an optional lead, the body, and back / next.
import { useEffect, useRef, type ReactNode } from 'react'
import { isTyping } from '../reveal.ts'
import { engineFinished, neighbour, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'
import { Back, Spinner } from './Icons.tsx'

interface Props {
  lead?: ReactNode
  children?: ReactNode
  /** Text key for the next button; defaults to ui.common.next. */
  nextKey?: string
  canNext?: boolean
  /** Shown beside a disabled next button: why the user cannot continue yet. */
  hintKey?: string
  /** Runs before moving on; return false to stay. */
  beforeNext?: () => Promise<boolean>
  hideNext?: boolean
  hideBack?: boolean
  /** Replaces the heading text (key); defaults to the step's title. */
  titleKey?: string
  /** Next also needs the engine to count this step as done or skipped (default). Off
   *  only where beforeNext itself makes the engine finish the step. */
  engineGate?: boolean
  /** When this becomes truthy (or changes) a result has just appeared: Continue takes the focus as soon as it can be used,
   *  unless the person is typing in a field. */
  revealKey?: unknown
  /** Put in place of the Back button (a page with its own way back). */
  navStart?: ReactNode
  /** Next is not the main button now: the page has another action the person must do first. */
  quietNext?: boolean
  /** Put in place of the Next button (a page with its own primary button). */
  navEnd?: ReactNode
}

export default function StepFrame(props: Props) {
  const { lead, children, nextKey = 'ui.common.next', hintKey, beforeNext, hideNext, hideBack, titleKey, engineGate = true, navStart, navEnd, quietNext } = props
  const { t } = useI18n()
  const { state, catalog, go } = useWizard()
  const nav = useCall()
  const h1 = useRef<HTMLHeadingElement>(null)
  const nextBtn = useRef<HTMLButtonElement>(null)
  const pending = useRef<unknown>(null)
  const step = state.current
  const title = titleKey ?? catalog.steps.find((s) => s.id === step)?.title ?? `step.${step}.title`
  const prev = neighbour(catalog, step, -1)
  const next = neighbour(catalog, step, 1)
  const canNext = (props.canNext ?? true) && (!engineGate || engineFinished(state, step))

  useEffect(() => {
    h1.current?.focus()
  }, [step])

  const usable = canNext && !nav.busy
  const seenKey = useRef(props.revealKey) // what was there when the step opened is not news: the heading keeps the focus
  useEffect(() => {
    if (props.revealKey !== seenKey.current) pending.current = props.revealKey || null
    seenKey.current = props.revealKey
  }, [props.revealKey])
  useEffect(() => {
    if (!pending.current || !usable || !nextBtn.current) return
    pending.current = null
    if (!isTyping()) nextBtn.current.focus()
  }, [props.revealKey, usable])

  const onNext = () =>
    nav.run(async () => {
      if (beforeNext && !(await beforeNext())) return
      if (next) await go(next)
    })
  const onBack = () => nav.run(async () => (prev ? go(prev) : undefined))

  return (
    <section className="step" aria-labelledby="step-title">
      <header className="step-head">
        <h1 id="step-title" ref={h1} tabIndex={-1}>
          {t(title)}
        </h1>
        {lead && <div className="lead">{lead}</div>}
      </header>
      <div className="step-body">{children}</div>
      <ErrorNotice error={nav.error} />
      <nav className="step-nav" aria-label={t('ui.common.nav_label')}>
        {navStart ? (
          <div className="nav-start">{navStart}</div>
        ) : prev && !hideBack ? (
          <button type="button" className="btn ghost" onClick={onBack} disabled={nav.busy}>
            <Back />
            {t('ui.common.back')}
          </button>
        ) : (
          <span />
        )}
        {navEnd && <div className="nav-end">{navEnd}</div>}
        {!navEnd && next && !hideNext && (
          <div className="nav-end">
            {!canNext && hintKey && (
              <p className="nav-hint" id="next-hint">
                {t(hintKey)}
              </p>
            )}
            <button
              type="button"
              ref={nextBtn}
              className={quietNext ? 'btn' : 'btn primary'}
              onClick={onNext}
              disabled={!canNext || nav.busy}
              aria-describedby={!canNext && hintKey ? 'next-hint' : undefined}
            >
              {nav.busy && <Spinner />}
              {t(nextKey)}
            </button>
          </div>
        )}
      </nav>
    </section>
  )
}
