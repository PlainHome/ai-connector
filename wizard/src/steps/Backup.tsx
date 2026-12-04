// The safety backup: a full backup before anything changes, with live progress.
import { useEffect, useRef, useState } from 'react'
import type { BackupStatus } from '../api/types.ts'
import BackupCopy from '../components/BackupCopy.tsx'
import ErrorNotice from '../components/ErrorNotice.tsx'
import { Alert, Archive, Check, Spinner } from '../components/Icons.tsx'
import KitWarning from '../components/KitWarning.tsx'
import Fold from '../components/Fold.tsx'
import LinkOut from '../components/LinkOut.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { bringIntoView } from '../reveal.ts'
import { useCall } from '../useCall.ts'

export default function Backup() {
  const { t, has } = useI18n()
  const client = useApi()
  const { state, refresh, resync } = useWizard()
  const call = useCall()
  const [status, setStatus] = useState<BackupStatus | null>(null)
  const skipped = state.steps.backup === 'skipped'
  // Set when a backup event arrives: such an event is newer than the answer
  // to a start call that is still under way (Home Assistant may refuse at once).
  const eventSeen = useRef(false)
  const copyCall = useCall()
  const copyEventSeen = useRef(false)
  const refreshRef = useRef(refresh)
  useEffect(() => {
    refreshRef.current = refresh
  }, [refresh])

  useEffect(() => {
    let live = true
    client.backupStatus().then((s) => live && setStatus(s), () => live && setStatus({ state: 'idle' }))
    const close = client.events({
      backup: (b) => {
        eventSeen.current = true
        copyEventSeen.current = true
        setStatus(b)
        if (b.state === 'done' || b.state === 'failed') void refreshRef.current().catch(() => undefined)
      },
    })
    return () => {
      live = false
      close()
    }
  }, [client, resync])

  const start = () =>
    call.run(async () => {
      eventSeen.current = false
      const r = await client.backupStart()
      if (!eventSeen.current) setStatus(r)
    })

  // The copy on this computer: a separate action; events of the same kind carry its progress.
  const startCopy = () =>
    copyCall.run(async () => {
      copyEventSeen.current = false
      const r = await client.backupCopy()
      if (!copyEventSeen.current) setStatus(r)
    })

  const s = status?.state
  // the notice is brought into view only when the backup ran in this visit
  const ranHere = useRef(false)
  const doneRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (s === 'running') ranHere.current = true
    else if (s === 'done' && ranHere.current && !skipped) bringIntoView(doneRef.current)
  }, [s, skipped])
  // The engine sends the stage as a text key (engine.stage.*).
  const stageText = status?.stage && has(status.stage) ? t(status.stage) : t('ui.backup.working')

  // The engine's done stage repeats "ready", which the title already says: for
  // the stages the UI knows, show only the detail; otherwise the engine's text.
  const doneKey = status?.stage ? `ui.backup.done_detail.${status.stage.split('.').pop()}` : ''
  const doneDetail = !status?.stage ? null : has(doneKey) ? t(doneKey) : has(status.stage) ? t(status.stage) : null

  return (
    <StepFrame lead={<p>{t('ui.backup.lead')}</p>} canNext={s === 'done' || skipped} quietNext={!skipped && (s === 'idle' || s === undefined || s === 'failed')} hintKey="ui.backup.hint_next">
      {skipped && <p className="notice notice-info">{t('ui.backup.skipped')}</p>}
      {!skipped && (s === 'idle' || s === undefined) && (
        <>
          <ul className="plain-points">
            <li>{t('ui.backup.point.1')}</li>
            <li>{t('ui.backup.point.2')}</li>
            <li>{t('ui.backup.point.3')}</li>
          </ul>
          <div className="actions">
            <button type="button" className="btn primary" onClick={() => void start()} disabled={call.busy || !status}>
              {call.busy ? <Spinner /> : <Archive />}
              {t('ui.backup.start')}
            </button>
          </div>
        </>
      )}

      <div role="status" aria-live="polite">
        {s === 'running' && (
          <div className="progress-card">
            <Spinner className="progress-spin" />
            <div>
              <p className="progress-title">{t('ui.backup.running')}</p>
              <p className="progress-stage">{stageText}</p>
              <p className="field-hint">{t('ui.backup.running_note')}</p>
            </div>
            <div className="bar" aria-hidden="true"><span /></div>
          </div>
        )}
        {s === 'done' && (
          <div className="notice notice-ok" ref={doneRef}>
            <Check className="notice-icon" />
            <div className="notice-body">
              <p className="notice-title">{t('ui.backup.done')}</p>
              {status?.name && <p>{t('ui.backup.done_name', { name: status.name })}</p>}
              <Fold title={t('ui.common.details')}>
                {doneDetail && <p>{doneDetail}</p>}
                <p>{t(status?.encrypted ? 'ui.backup.see_desc_encrypted' : 'ui.backup.see_desc')}</p>
              </Fold>
            </div>
          </div>
        )}
      </div>

      {/* An encrypted backup: the warning comes first, before the link and the copy. */}
      {s === 'done' && !skipped && status?.encrypted && (
        <KitWarning
          proven={!!status.kit_proven}
          onProven={() => setStatus((cur) => (cur ? { ...cur, kit_proven: true } : cur))}
        />
      )}
      {s === 'done' && !skipped && (
        <LinkOut link="backup_overview" titleKey="ui.backup.see_link" />
      )}

      {s === 'done' && status && !skipped && <BackupCopy status={status} starting={copyCall.busy} onStart={() => void startCopy()} />}
      <ErrorNotice error={copyCall.error} onRetry={() => void startCopy()} />

      {s === 'failed' && (
        <div className="notice notice-bad" role="alert">
          <Alert className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.backup.failed')}</p>
            {status?.error && <p>{has(status.error) ? t(status.error) : t('ui.plan.error_unknown')}</p>}
            <p>{t('ui.backup.failed_next')}</p>
            <button type="button" className="btn primary" onClick={() => void start()} disabled={call.busy}>
              {t('ui.common.retry')}
            </button>
          </div>
        </div>
      )}
      <ErrorNotice error={call.error} onRetry={() => void start()} />
    </StepFrame>
  )
}
