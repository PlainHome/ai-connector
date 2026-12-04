// Sign in on Home Assistant's own page. The password is typed there, never here;
// this tab goes to Home Assistant and comes back.
import ErrorNotice from '../components/ErrorNotice.tsx'
import { Alert, Check, Shield, Spinner } from '../components/Icons.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { ApiError } from '../api/client.ts'
import { navigate } from '../navigate.ts'
import { sameOrigin } from '../url.ts'
import { useReveal } from '../reveal.ts'
import { useCall } from '../useCall.ts'

export default function SignIn({ failed }: { failed: boolean }) {
  const { t } = useI18n()
  const client = useApi()
  const { state } = useWizard()
  const call = useCall()
  const okRef = useReveal<HTMLDivElement>(state.signed_in)
  // Later steps are finished but nobody is signed in: the program was closed
  // (or the sign-in ended) after the person had got past this step.
  const resumed = !state.signed_in && (['backup', 'assistants', 'access', 'connect', 'backups'] as const).some((s) => state.steps[s] === 'done' || state.steps[s] === 'skipped')

  // The whole set-up was finished earlier and the program was opened again.
  const restart = !state.signed_in && state.steps.done === 'done'

  const begin = () =>
    call.run(async () => {
      const r = await client.signInBegin()
      // Only to Home Assistant's own sign-in page, on the address the user picked.
      if (!sameOrigin(r.authorize_url, state.base_url) || !navigate(r.authorize_url)) throw new ApiError(-1, 'ui.common.bad_link')
    })

  return (
    <StepFrame lead={<p>{t('ui.signin.lead')}</p>} canNext={state.signed_in} quietNext={!state.signed_in} hintKey="ui.signin.hint_next">
      {state.signed_in ? (
        <div className="notice notice-ok" ref={okRef}>
          <Check className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">
              {state.facts?.user_name ? t('ui.signin.done_as', { name: state.facts.user_name }) : t('ui.signin.done')}
            </p>
          </div>
        </div>
      ) : (
        <>
          {!failed && restart && <p className="aside-note">{t('ui.signin.restart')}</p>}
          {!failed && !restart && resumed && <p className="aside-note">{t('ui.signin.resumed')}</p>}
          {failed && (
            <div className="notice notice-bad" role="alert">
              <Alert className="notice-icon" />
              <div className="notice-body">
                <p className="notice-title">{t('ui.signin.failed')}</p>
                <p>{t('ui.signin.failed_next')}</p>
              </div>
            </div>
          )}
          <ol className="seq">
            <li>{t('ui.signin.how.1')}</li>
            <li>{t('ui.signin.how.2')}</li>
            <li>{t('ui.signin.how.3')}</li>
          </ol>
          <p className="legend-line">
            <Shield />
            {t('ui.signin.password_note')}
          </p>
          <p className="aside-note">{t('ui.signin.admin_note')}</p>
          <div className="actions">
            <button type="button" className="btn primary" onClick={() => void begin()} disabled={call.busy}>
              {call.busy && <Spinner />}
              {t(failed ? 'ui.signin.retry' : 'ui.signin.open')}
            </button>
          </div>
          <ErrorNotice error={call.error} onRetry={() => void begin()} readOnly />
        </>
      )}
    </StepFrame>
  )
}
