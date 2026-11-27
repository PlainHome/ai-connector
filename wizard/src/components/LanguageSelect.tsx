// Language choice; changing it reloads the catalogue through the wizard.
import { useId } from 'react'
import { useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'
import { Globe } from './Icons.tsx'

/** Under the rail and at the foot of a narrow page: a language no native speaker has read says so, in that language and in English. */
export function LanguageNote() {
  const { t } = useI18n()
  const { catalog } = useWizard()
  const current = catalog.languages.find((l) => l.code === catalog.lang)
  if (!current || current.reviewed || current.code === 'en') return null
  return (
    <div className="lang-note">
      <p lang={current.code}>{t('ui.common.unreviewed')}</p>
      <p lang="en">{t('ui.common.unreviewed_english')}</p>
    </div>
  )
}

/** The label is always there: a person must be able to find the way out of a language they cannot read. */
export default function LanguageSelect() {
  const { t } = useI18n()
  const { catalog, changeLang } = useWizard()
  const id = useId()
  const call = useCall()
  if (catalog.languages.length < 2) return null
  return (
    <div className="lang">
      <label htmlFor={id} className="lang-label">
        <Globe />
        <span>{t('ui.common.language')}</span>
      </label>
      <select id={id} value={catalog.lang} disabled={call.busy} onChange={(e) => void call.run(() => changeLang(e.target.value))}>
        {catalog.languages.map((l) => (
          <option key={l.code} value={l.code} lang={l.code}>
            {l.name}
          </option>
        ))}
      </select>
      <ErrorNotice error={call.error} />
    </div>
  )
}
