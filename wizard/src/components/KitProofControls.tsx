// The proof that the person holds the emergency kit's key: choose the kit file
// (read on this computer, compared by the program, never uploaded) or type the
// last four characters of the key. The program answers only yes or no. Used on
// the safety backup step, the Automatic backups step and the last page.
import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { useApi } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { KIT_MAX_BYTES, proofBodyBytes } from '../kit.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'
import { Alert, Check, Spinner } from './Icons.tsx'

type Verdict = 'bad_file' | 'bad_last4' | 'too_big' | 'unreadable' | null

interface Props {
  proven: boolean
  onProven: () => void
}

export default function KitProofControls({ proven, onProven }: Props) {
  const { t } = useI18n()
  const client = useApi()
  const call = useCall()
  const [verdict, setVerdict] = useState<Verdict>(null)
  const [last4, setLast4] = useState('')
  const fileInput = useRef<HTMLInputElement>(null)
  const okRef = useRef<HTMLDivElement>(null)
  // The proof controls go away on success: keep the focus on the answer.
  const wasProven = useRef(proven)
  useEffect(() => {
    if (proven && !wasProven.current) okRef.current?.focus()
    wasProven.current = proven
  }, [proven])
  const ids = { file: useId(), last4: useId(), last4Hint: useId(), verdict: useId() }

  const send = async (req: { file?: string; last4?: string }, bad: Verdict) => {
    const r = await call.run(() => client.kitVerify(req))
    if (!r) return
    if (r.ok) {
      setVerdict(null)
      onProven()
    } else {
      setVerdict(bad)
    }
  }

  const chooseFile = async (f: File | undefined) => {
    setVerdict(null)
    // on every path: let the same file be chosen again
    if (fileInput.current) fileInput.current.value = ''
    if (!f) return
    if (f.size > KIT_MAX_BYTES) {
      setVerdict('too_big')
      return
    }
    let text: string
    try {
      text = await f.text()
    } catch {
      setVerdict('unreadable')
      return
    }
    if (proofBodyBytes(text) > KIT_MAX_BYTES) {
      setVerdict('too_big')
      return
    }
    await send({ file: text }, 'bad_file')
  }

  const submitLast4 = (e: FormEvent) => {
    e.preventDefault()
    setVerdict(null)
    void send({ last4: last4.trim() }, 'bad_last4')
  }

  return (
    <>
  {proven ? (
    <div className="notice notice-ok" role="status" tabIndex={-1} ref={okRef}>
      <Check className="notice-icon" />
      <div className="notice-body">
        <p className="notice-title">{t('ui.backups.kit_ok')}</p>
      </div>
    </div>
  ) : (
    <div className="kit-proof">
      <div className="kit-way">
        <label htmlFor={ids.file} className="kit-label">
          {t('ui.backups.kit_file_label')}
        </label>
        <input
          id={ids.file}
          ref={fileInput}
          type="file"
          accept=".txt,text/plain"
          disabled={call.busy}
          aria-describedby={`${ids.file}-note${verdict ? ' ' + ids.verdict : ''}`}
          onChange={(e) => void chooseFile(e.target.files?.[0])}
        />
        <p className="field-hint" id={`${ids.file}-note`}>
          {t('ui.backups.kit_file_note')}
        </p>
      </div>
      <p className="kit-or" aria-hidden="true">
        {t('ui.backups.kit_or')}
      </p>
      <form className="kit-way field" onSubmit={submitLast4}>
        <label htmlFor={ids.last4} className="kit-label">
          {t('ui.backups.kit_last4_label')}
        </label>
        <div className="kit-last4">
          <input
            id={ids.last4}
            type="text"
            className="kit-input"
            value={last4}
            maxLength={4}
            size={6}
            autoComplete="off"
            autoCapitalize="off"
            spellCheck={false}
            aria-describedby={`${ids.last4Hint}${verdict ? ' ' + ids.verdict : ''}`}
            onChange={(e) => setLast4(e.target.value)}
            disabled={call.busy}
          />
          <button type="submit" className="btn" disabled={call.busy || last4.trim().length !== 4}>
            {t('ui.backups.kit_last4_button')}
          </button>
        </div>
        <p className="field-hint" id={ids.last4Hint}>
          {t('ui.backups.kit_last4_hint')}
        </p>
      </form>
      <div aria-live="polite">
        {call.busy && (
          <p className="status-line" role="status">
            <Spinner />
            {t('ui.backups.kit_checking')}
          </p>
        )}
      </div>
      {verdict && (
        <div className="notice notice-bad" role="alert" id={ids.verdict}>
          <Alert className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">
              {t(
                verdict === 'bad_file'
                  ? 'ui.backups.kit_bad_file'
                  : verdict === 'bad_last4'
                    ? 'ui.backups.kit_bad_last4'
                    : verdict === 'too_big'
                      ? 'ui.backups.kit_file_too_big'
                      : 'ui.backups.kit_file_unreadable',
              )}
            </p>
          </div>
        </div>
      )}
      <ErrorNotice error={call.error} />
    </div>
  )}
    </>
  )
}
