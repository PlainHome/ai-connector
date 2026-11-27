// The colour theme: follow the computer, light, or dark. Kept by the engine.
import { useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { THEMES, type Theme } from '../api/types.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'

export default function ThemeSwitch() {
  const { t } = useI18n()
  const { state, changeTheme } = useWizard()
  const call = useCall()
  return (
    <div className="theme" role="group" aria-label={t('ui.theme.label')}>
      <span className="theme-label" aria-hidden="true">
        {t('ui.theme.label')}
      </span>
      <div className="theme-options">
        {THEMES.map((th: Theme) => (
          <button
            key={th}
            type="button"
            className="theme-option"
            aria-pressed={state.theme === th}
            disabled={call.busy}
            onClick={() => state.theme !== th && void call.run(() => changeTheme(th))}
          >
            {t(`ui.theme.${th}`)}
          </button>
        ))}
      </div>
      <ErrorNotice error={call.error} />
    </div>
  )
}
