// After "Finish": the program has stopped and revoked its sign-in.
import { useEffect, useRef } from 'react'
import { Shield } from '../components/Icons.tsx'
import { useI18n } from '../i18n.ts'

export default function Stopped() {
  const { t } = useI18n()
  const h1 = useRef<HTMLHeadingElement>(null)
  useEffect(() => h1.current?.focus(), [])
  return (
    <section className="step stopped" aria-labelledby="step-title">
      <Shield className="stopped-icon" />
      <h1 id="step-title" ref={h1} tabIndex={-1}>
        {t('ui.stopped.heading')}
      </h1>
      <p className="lead">{t('ui.stopped.body')}</p>
      <p>{t('ui.stopped.close')}</p>
    </section>
  )
}
