// What the program found out about this Home Assistant, in plain words, and
// anything that has to be fixed first.
import { useEffect, useState } from 'react'
import type { CheckResult } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import { Alert, Info, Refresh, Spinner } from '../components/Icons.tsx'
import LinkOut from '../components/LinkOut.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'

export default function Check() {
  const { t } = useI18n()
  const client = useApi()
  const { refresh } = useWizard()
  const call = useCall()
  const [result, setResult] = useState<CheckResult | null>(null)

  const run = () =>
    call.run(async () => {
      setResult(await client.check())
      await refresh()
    })

  useEffect(() => {
    void run()
    // The check is read-only; run it once when the step opens.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const blocking = result?.problems.filter((p) => p.severity === 'block') ?? []
  const info = result?.problems.filter((p) => p.severity === 'info') ?? []
  const f = result?.facts
  // The engine passes Home Assistant's own words; show them in plain ones.
  const installName = (raw: string) => {
    const kind = /supervised/i.test(raw) ? 'supervised' : /container/i.test(raw) ? 'container' : /core/i.test(raw) ? 'core' : /\bos\b|operating/i.test(raw) ? 'os' : ''
    return kind ? t(`ui.check.install.${kind}`) : raw ? t('ui.check.install.other') : t('ui.check.install.unknown')
  }

  return (
    <StepFrame lead={<p>{t('ui.check.lead')}</p>} canNext={!!result?.ok} hintKey={result && !result.ok ? 'ui.check.hint_next' : undefined}>
      <div role="status" className="status-line">
        {call.busy && (
          <>
            <Spinner />
            {t('ui.check.running')}
          </>
        )}
        {!call.busy && result?.ok && t('ui.check.all_good')}
      </div>
      <ErrorNotice error={call.error} onRetry={() => void run()} readOnly />

      {f && (
        <dl className="facts">
          <div>
            <dt>{t('ui.check.fact.version')}</dt>
            <dd>{f.version}</dd>
          </div>
          <div>
            <dt>{t('ui.check.fact.installation')}</dt>
            <dd>{installName(f.installation_type)}</dd>
          </div>
          <div>
            <dt>{t('ui.check.fact.user')}</dt>
            <dd>{t(f.is_admin ? 'ui.check.fact.user_admin' : 'ui.check.fact.user_not_admin', { name: f.user_name })}</dd>
          </div>
          {f.location_name && (
            <div>
              <dt>{t('ui.check.fact.home')}</dt>
              <dd>{f.location_name}</dd>
            </div>
          )}
        </dl>
      )}

      {blocking.length > 0 && (
        <section className="block" aria-labelledby="c-block">
          <h2 id="c-block">{t('ui.check.blocking_heading')}</h2>
          <ul className="problems">
            {blocking.map((p) => (
              <li key={p.code} className="notice notice-bad">
                <Alert className="notice-icon" />
                <div className="notice-body">
                  <p className="notice-title">{t(p.text)}</p>
                  {p.link && <LinkOut href={p.link} titleKey="ui.check.problem_link" descKey="ui.check.problem_link_desc" />}
                </div>
              </li>
            ))}
          </ul>
        </section>
      )}

      {info.length > 0 && (
        <section className="block" aria-labelledby="c-info">
          <h2 id="c-info">{t('ui.check.info_heading')}</h2>
          <ul className="problems">
            {info.map((p) => (
              <li key={p.code} className="notice notice-info">
                <Info className="notice-icon" />
                <div className="notice-body">
                  <p>{t(p.text)}</p>
                  {p.link && <LinkOut href={p.link} titleKey="ui.check.problem_link" descKey="ui.check.problem_link_desc" />}
                </div>
              </li>
            ))}
          </ul>
        </section>
      )}

      {result && !call.busy && (
        <div className="actions">
          <button type="button" className="btn small" onClick={() => void run()}>
            <Refresh />
            {t('ui.common.check_again')}
          </button>
        </div>
      )}
    </StepFrame>
  )
}
