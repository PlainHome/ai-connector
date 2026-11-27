// The engine named a step this wizard does not know: say so, offer a way back.
import { useEffect, useRef } from 'react'
import type { StepId } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import { Alert } from '../components/Icons.tsx'
import { useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'

export default function UnknownStep({ back }: { back: StepId }) {
  const { t } = useI18n()
  const { go, catalog } = useWizard()
  const call = useCall()
  const h1 = useRef<HTMLHeadingElement>(null)
  useEffect(() => h1.current?.focus(), [])
  const title = catalog.steps.find((s) => s.id === back)?.title ?? 'step.welcome.title'
  return (
    <section className="step" aria-labelledby="step-title">
      <Alert className="stopped-icon" />
      <h1 id="step-title" ref={h1} tabIndex={-1}>
        {t('ui.unknown.heading')}
      </h1>
      <p className="lead">{t('ui.unknown.body')}</p>
      <div className="actions start">
        <button type="button" className="btn primary" onClick={() => void call.run(() => go(back))} disabled={call.busy}>
          {t('ui.unknown.back', { step: t(title) })}
        </button>
      </div>
      <ErrorNotice error={call.error} />
    </section>
  )
}
