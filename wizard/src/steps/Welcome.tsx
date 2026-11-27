// What the program will do, what it changes and what it never does. The lists
// are read from the catalogue by key prefix, so new items appear by themselves.
import { ChangeMark } from '../components/Marks.tsx'
import { Shield } from '../components/Icons.tsx'
import { usePromise, useWizard } from '../context.ts'
import { useCall } from '../useCall.ts'
import Fold from '../components/Fold.tsx'
import ErrorNotice from '../components/ErrorNotice.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { keysWithPrefix, useI18n } from '../i18n.ts'

export default function Welcome() {
  const { t, texts } = useI18n()
  const { go } = useWizard()
  const promise = usePromise()
  const nav = useCall()
  const does = keysWithPrefix(texts, 'welcome.does.')
  const changes = keysWithPrefix(texts, 'welcome.changes.')
  const never = keysWithPrefix(texts, 'welcome.never.')
  return (
    <StepFrame titleKey="welcome.heading" nextKey="welcome.start" lead={<p>{t('welcome.intro')}</p>}>
      <section className="block" aria-labelledby="w-does">
        <h2 id="w-does">{t('welcome.does.heading')}</h2>
        <ol className="seq">
          {does.map((k) => (
            <li key={k}>{t(k)}</li>
          ))}
        </ol>
      </section>

      {/* The two things a person must know before starting; the long lists are behind "Details". */}
      <p className="is-emph">{t('ui.welcome.key_warning')}</p>
      <p>
        {t('ui.welcome.never_short')}{' '}
        <button type="button" className="promise-link" onClick={promise.open}>
          {t('ui.promise.link')}
        </button>
      </p>

      <Fold title={t('ui.welcome.details')} className="welcome-details">
        <section className="block" aria-labelledby="w-changes">
          <h2 id="w-changes">{t('welcome.changes.heading')}</h2>
          <p className="legend-line">
            <ChangeMark />
            {t('ui.welcome.change_mark')}
          </p>
          <ul className="marked">
            {changes.map((k) => (
              <li key={k} className={k.endsWith('token_scope') ? 'is-emph' : undefined}>
                <ChangeMark />
                <span>{t(k)}</span>
              </li>
            ))}
          </ul>
        </section>

        <section className="block" aria-labelledby="w-never">
          <h2 id="w-never">{t('welcome.never.heading')}</h2>
          <ul className="marked marked-never">
            {never.map((k) => (
              <li key={k}>
                <Shield className="mark-never" />
                <span>{t(k)}</span>
              </li>
            ))}
          </ul>
        </section>

        <p className="aside-note">{t('welcome.early_build')}</p>
      </Fold>

      {/* Two ways on: the Start button below is for people who already have Home Assistant. */}
      <section className="block way-install" aria-labelledby="w-install">
        <h2 id="w-install" tabIndex={-1}>{t('ui.welcome.install_heading')}</h2>
        <p>{t('ui.welcome.install_short')}</p>
        <div className="actions start">
          <button type="button" className="btn" onClick={() => void nav.run(() => go('install'))} disabled={nav.busy}>
            {t('ui.welcome.install_button')}
          </button>
        </div>
        <ErrorNotice error={nav.error} />
        <Fold title={t('ui.welcome.install_details')}>
          <p>{t('ui.welcome.install_body')}</p>
        </Fold>
        <p className="field-hint">{t('ui.welcome.start_note')}</p>
      </section>
    </StepFrame>
  )
}
