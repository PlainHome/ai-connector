// A failed call in plain words, with a retry. Nothing technical is on screen:
// the engine logs the error, and "Copy details for a helper" puts a short block
// on the clipboard for whoever helps.
import { useContext, useState } from 'react'
import type { ApiError } from '../api/client.ts'
import { WizardContext } from '../context.ts'
import { useI18n, type Params } from '../i18n.ts'
import { Alert, Refresh } from './Icons.tsx'
import ReportButton from './ReportButton.tsx'

interface Props {
  error: ApiError | null
  onRetry?: () => void
  /** The failed call only reads, so an unknown error can say nothing changed. */
  readOnly?: boolean
  /** Inside the report button's own notice: no second report button. */
  nested?: boolean
}

type Copied = 'no' | 'yes' | 'failed'

async function copyText(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard?.writeText) {
      await navigator.clipboard.writeText(text)
      return true
    }
  } catch {
    // fall through to the old way
  }
  try {
    const ta = document.createElement('textarea')
    ta.value = text
    ta.setAttribute('readonly', '')
    ta.style.position = 'fixed'
    ta.style.opacity = '0'
    document.body.appendChild(ta)
    ta.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(ta)
    return ok
  } catch {
    return false
  }
}

export default function ErrorNotice({ error, onRetry, readOnly, nested }: Props) {
  const { t, has } = useI18n()
  const wizard = useContext(WizardContext)
  const [copied, setCopied] = useState<Copied>('no')
  const [block, setBlock] = useState('')
  if (!error) return null
  const gone = error.status === 0
  // A step named in the answer is shown by its title, never by its id.
  const params: Params = {}
  for (const [k, v] of Object.entries(error.params ?? {})) {
    params[k] = k === 'step' && has(`step.${v}.title`) ? t(`step.${v}.title`) : v
  }
  const message = has(error.error) ? t(error.error, params) : t(readOnly ? 'ui.common.error_generic_readonly' : 'ui.common.error_generic')
  const shown = gone ? t('error.network') : message

  const copy = async () => {
    // Plain lines for a helper: what was shown, the key, the status, the call,
    // the engine's detail (scrubbed by the server), the program's version, the
    // time and the log file's place. Never a secret; it does hold the
    // computer's user name (in the path) and the Home Assistant address.
    const text = [
      t('ui.common.copy_line.shown', { text: shown }),
      t('ui.common.copy_line.key', { key: error.error }),
      t('ui.common.copy_line.status', { status: error.status }),
      ...(error.route ? [t('ui.common.copy_line.route', { route: error.route })] : []),
      ...(error.detail ? [t('ui.common.copy_line.detail', { detail: error.detail })] : []),
      t('ui.common.copy_line.version', { version: wizard?.catalog.version || '-' }),
      t('ui.common.copy_line.time', { time: new Date().toISOString() }),
      ...(wizard?.catalog.log_file ? [t('ui.common.copy_line.logfile', { path: wizard.catalog.log_file })] : []),
    ].join('\n')
    setBlock(text)
    setCopied((await copyText(text)) ? 'yes' : 'failed')
  }

  return (
    <div className="notice notice-bad" role="alert">
      <Alert className="notice-icon" />
      <div className="notice-body">
        <p className="notice-title">{shown}</p>
        {gone && <p>{t('ui.common.error_network_next')}</p>}
        {!gone && onRetry && (
          <button type="button" className="btn small" onClick={onRetry}>
            <Refresh />
            {t('ui.common.retry')}
          </button>
        )}
        {!gone && error.detail && <p>{t('ui.common.copy_hint')}</p>}
        <p>
          <button type="button" className="link-button" onClick={() => void copy()}>
            {t('ui.common.copy_details')}
          </button>
        </p>
        <p role="status" aria-live="polite">
          {copied === 'yes' && t('ui.common.copy_done')}
          {copied === 'failed' && t('ui.common.copy_failed')}
        </p>
        {!nested && <ReportButton />}
        {copied === 'failed' && <textarea className="copy-block" aria-label={t('ui.common.copy_box_label')} readOnly rows={5} value={block} onFocus={(e) => e.currentTarget.select()} />}
      </div>
    </div>
  )
}
