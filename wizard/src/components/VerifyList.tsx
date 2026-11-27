// After applying: per assistant, whether the token reaches Home Assistant AND
// whether its own changes (token, settings file) were made. Both facts are
// shown; neither hides the other.
import type { AppliedChange, AssistantId, VerifyResult } from '../api/types.ts'
import { assistantChangesOk } from '../connect.ts'
import { useI18n } from '../i18n.ts'
import { Alert, Check } from './Icons.tsx'

interface Props {
  verify: Record<string, VerifyResult>
  assistants: AssistantId[]
  changes: AppliedChange[]
}

export default function VerifyList({ verify, assistants, changes }: Props) {
  const { t, tn, has } = useI18n()
  const ids = [...assistants.filter((id) => verify[id]), ...Object.keys(verify).filter((id) => !assistants.includes(id as AssistantId))]
  return (
    <section className="block" aria-labelledby="c-verify">
      <h2 id="c-verify">{t('ui.connect.verify_heading')}</h2>
      <ul className="verify">
        {ids.map((id) => {
          const v = verify[id]
          const name = has(`ui.assistant.${id}.name`) ? t(`ui.assistant.${id}.name`) : id
          const filesOk = assistantChangesOk(changes, id as AssistantId)
          const ok = v.ok && filesOk
          return (
            <li key={id} className={`verify-row ${ok ? 'is-ok' : 'is-failed'}`} data-assistant={id}>
              {ok ? <Check className="verify-icon" /> : <Alert className="verify-icon" />}
              <div>
                <p className="verify-title">
                  {v.ok ? tn('ui.connect.verify_ok', v.tools, { name, tools: v.tools }) : t('ui.connect.verify_failed', { name })}
                </p>
                {!v.ok && v.error && <p className="plan-error">{has(v.error) ? t(v.error) : t('ui.plan.error_unknown')}</p>}
                {!filesOk && <p className="plan-error">{t('ui.connect.verify_files_failed', { name })}</p>}
                {ok && (
                  <p className="verify-next">
                    {has(`ui.assistant.${id}.restart`) ? t(`ui.assistant.${id}.restart`) : t('ui.connect.restart_generic', { name })}
                  </p>
                )}
                {!ok && <p className="verify-next">{t('ui.connect.verify_failed_next')}</p>}
              </div>
            </li>
          )
        })}
      </ul>
    </section>
  )
}
