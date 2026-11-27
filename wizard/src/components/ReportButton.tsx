// "Save a report for a helper": one plain text file in the Downloads folder, made only
// when this button is pressed. Afterwards the place of the file is shown, with a
// button that shows the folder in the computer's file manager.
import { useId, useState } from 'react'
import type { ReportResult } from '../api/types.ts'
import { useApi } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'

export default function ReportButton({ hint = true }: { hint?: boolean }) {
  const { t } = useI18n()
  const client = useApi()
  const whatId = useId()
  const save = useCall()
  const show = useCall()
  const [saved, setSaved] = useState<ReportResult | null>(null)

  const onSave = () =>
    save.run(async () => {
      setSaved(await client.saveReport())
    })
  const onShow = () => show.run(() => client.showReport())

  return (
    <div className="report">
      <button type="button" className="link-button" onClick={() => void onSave()} disabled={save.busy} title={t('ui.report.what')} aria-describedby={hint ? whatId : undefined}>
        {t('ui.report.button')}
      </button>
      {/* The full explanation is the button's tooltip and its description. */}
      {hint && !saved && <p className="field-hint">{t('ui.report.short')}</p>}
      {hint && <span id={whatId} className="sr-only">{t('ui.report.what')}</span>}
      <div aria-live="polite">
        {saved && (
          <>
            <p className="field-hint">{t('ui.report.saved', { path: saved.path })}</p>
            <button type="button" className="link-button" onClick={() => void onShow()} disabled={show.busy}>
              {t('ui.report.show')}
            </button>
          </>
        )}
      </div>
      <ErrorNotice error={save.error ?? show.error} readOnly onRetry={undefined} nested />
    </div>
  )
}
