// "Keep a copy on this computer": the optional block on the safety backup
// page. It says why, where the file goes, how big it is and what it holds
// BEFORE the button, then shows progress, the full path of the saved file, and
// that Undo leaves the file alone.
import { useRef, useState } from 'react'
import type { BackupStatus } from '../api/types.ts'
import { formatBytes } from '../bytes.ts'
import { useI18n } from '../i18n.ts'
import Fold from './Fold.tsx'
import { Alert, Check, Download, Spinner } from './Icons.tsx'

interface Props {
  status: BackupStatus
  /** The start call is under way. */
  starting: boolean
  onStart: () => void
}

export default function BackupCopy({ status, starting, onStart }: Props) {
  const { t, has, lang } = useI18n()
  const copy = status.copy
  const [copied, setCopied] = useState(false)
  const [selected, setSelected] = useState(false)
  const pathRef = useRef<HTMLElement>(null)
  if (!copy) return null
  const size = status.size && status.size > 0 ? formatBytes(status.size, lang) : ''
  const running = copy.state === 'running'

  const copyPath = async () => {
    try {
      await navigator.clipboard.writeText(copy.path ?? '')
      setCopied(true)
    } catch {
      // No clipboard in this view: select the path so the person can copy it.
      const node = pathRef.current
      if (node) window.getSelection()?.selectAllChildren(node)
      setSelected(true)
    }
  }

  return (
    <section className="block copy-block" aria-labelledby="b-copy">
      <h2 id="b-copy">
        <Download />
        {t('ui.backup.copy.heading')}
      </h2>
      <Fold title={t('ui.common.details')}>
        <p>{t('ui.backup.copy.why')}</p>
      </Fold>

      {(copy.state === 'idle' || copy.state === 'failed') && (
        <>
          {status.encrypted && !status.kit_proven && <p className="is-emph kit-first-note">{t('ui.backup.copy.kit_first')}</p>}
          <ul className="plain-points">
            <li>{t('ui.backup.copy.where', { folder: copy.folder })}</li>
            {size && <li>{t('ui.backup.copy.size', { size })}</li>}
            <li>{t('ui.backup.copy.contents')}</li>
            <li className="is-emph">{t(status.encrypted ? 'ui.backup.copy.encrypted' : 'ui.backup.copy.plain')}</li>
          </ul>
          <p className="field-hint">{t('ui.backup.copy.optional')}</p>
          {copy.state === 'failed' && (
            <div className="notice notice-bad" role="alert">
              <Alert className="notice-icon" />
              <div className="notice-body">
                <p className="notice-title">{t('ui.backup.copy.failed')}</p>
                {copy.error && <p>{has(copy.error) ? t(copy.error, copy.params) : t('ui.plan.error_unknown')}</p>}
                <p>{t('ui.backup.copy.failed_next')}</p>
              </div>
            </div>
          )}
          <div className="actions start">
            <button type="button" className="btn" onClick={onStart} disabled={starting}>
              {starting ? <Spinner /> : <Download />}
              {size ? t('ui.backup.copy.button', { size }) : t('ui.backup.copy.button_nosize')}
            </button>
          </div>
        </>
      )}

      <div role="status" aria-live="polite">
        {running && (
          <div className="progress-card">
            <Spinner className="progress-spin" />
            <div>
              <p className="progress-title" id="copy-progress-title">
                {copy.total && copy.total > 0
                  ? t('ui.backup.copy.running', { done: formatBytes(copy.done ?? 0, lang), total: formatBytes(copy.total, lang) })
                  : t('ui.backup.copy.running_nototal', { done: formatBytes(copy.done ?? 0, lang) })}
              </p>
              <p className="field-hint">{t('ui.backup.copy.running_note')}</p>
            </div>
            <progress className="copy-progress" aria-labelledby="copy-progress-title" max={copy.total && copy.total > 0 ? copy.total : undefined} value={copy.total && copy.total > 0 ? (copy.done ?? 0) : undefined}>
              {formatBytes(copy.done ?? 0, lang)}
            </progress>
          </div>
        )}
        {copy.state === 'done' && (
          <div className="notice notice-ok">
            <Check className="notice-icon" />
            <div className="notice-body">
              <p className="notice-title">{t('ui.backup.copy.done')}</p>
              <p>
                {t('ui.backup.copy.path_label')} <code className="path" ref={pathRef}>{copy.path}</code>
              </p>
              <div className="actions start">
                <button type="button" className="btn small" onClick={() => void copyPath()}>
                  {t('ui.backup.copy.copy_path')}
                </button>
                {copied && <span className="field-hint">{t('ui.backup.copy.copied')}</span>}
                {selected && !copied && <span className="field-hint">{t('ui.backup.copy.press_copy')}</span>}
              </div>
              <p>{t('ui.backup.copy.undo_note')}</p>
            </div>
          </div>
        )}
      </div>
    </section>
  )
}
