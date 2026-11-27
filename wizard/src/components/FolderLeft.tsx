// After an Undo the working folder is still on this computer (Undo leaves it on purpose).
// This says so in plain words and offers two things: look at the folder, or delete it, after
// one more question that names the folder and says it cannot be taken back. The engine deletes
// only the folder it made itself, and refuses while the Full helper is still in place.
import { useState } from 'react'
import { useApi } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'
import { Spinner } from './Icons.tsx'

interface Props {
  folder: string
  /** The folder was deleted: the journal is read again. */
  onDeleted: (folder: string) => void
}

export default function FolderLeft({ folder, onDeleted }: Props) {
  const { t } = useI18n()
  const client = useApi()
  const show = useCall()
  const del = useCall()
  const [asking, setAsking] = useState(false)

  const remove = async () => {
    const r = await del.run(() => client.deleteFolder())
    if (r === undefined) return
    setAsking(false)
    onDeleted(folder)
  }

  return (
    <section className="block folder-left" aria-labelledby="d-folder">
      <h2 id="d-folder">{t('ui.done.folder_heading')}</h2>
      <p>{t('ui.done.folder_left', { folder })}</p>
      {!asking && (
        <div className="actions start">
          <button type="button" className="btn small" disabled={show.busy} onClick={() => void show.run(() => client.openFolder())}>
            {show.busy && <Spinner />}
            {t('ui.try.show_folder')}
          </button>
          <button type="button" className="btn danger-ghost small" onClick={() => setAsking(true)}>
            {t('ui.done.folder_delete')}
          </button>
        </div>
      )}
      <ErrorNotice error={show.error} onRetry={() => void show.run(() => client.openFolder())} />
      {asking && (
        <div className="confirm-box" role="group" aria-labelledby="d-folder-q">
          <p className="notice-title" id="d-folder-q">
            {t('ui.done.folder_confirm', { folder })}
          </p>
          <div className="actions start">
            <button type="button" className="btn danger" onClick={() => void remove()} disabled={del.busy}>
              {del.busy && <Spinner />}
              {t('ui.done.folder_yes')}
            </button>
            <button type="button" className="btn ghost" onClick={() => setAsking(false)} disabled={del.busy}>
              {t('ui.common.cancel')}
            </button>
          </div>
        </div>
      )}
      <ErrorNotice error={del.error} onRetry={() => void remove()} />
    </section>
  )
}
