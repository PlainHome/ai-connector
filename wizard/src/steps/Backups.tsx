// Automatic backups: say what will be turned on, turn it on with a click, then
// make the user PROVE they hold the emergency kit before going on.
import { useEffect, useState } from 'react'
import type { BackupsApplyRequest, BackupsView } from '../api/types.ts'
import { agentFor, agentsToSend, BACKUP_COPIES_KEPT, backupsPage, initialPicked, type ProviderId } from '../backups.ts'
import BackupPlaces from '../components/BackupPlaces.tsx'
import ErrorNotice from '../components/ErrorNotice.tsx'
import Fold from '../components/Fold.tsx'
import { Check, Info, Spinner } from '../components/Icons.tsx'
import KitProof from '../components/KitProof.tsx'
import KitWarning from '../components/KitWarning.tsx'
import LinkOut from '../components/LinkOut.tsx'
import { ChangeMark } from '../components/Marks.tsx'
import OffsiteChoice from '../components/OffsiteChoice.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useReveal } from '../reveal.ts'
import { useCall } from '../useCall.ts'

export default function Backups() {
  const { t, tn } = useI18n()
  const client = useApi()
  const load = useCall()
  const save = useCall()
  const [view, setView] = useState<BackupsView | null>(null)
  const [picked, setPicked] = useState<Set<ProviderId>>(new Set())
  // True once "Turn on" was pressed in this visit; only that, or Home Assistant
  // already having automatic backups, lets Next send automatic: true.
  const [turnedOn, setTurnedOn] = useState(false)
  // True once the person proved they hold the key (the engine said yes).
  const [kitProven, setKitProven] = useState(false)
  // The deliberate way out (a tick); recorded by the engine when Continue is pressed.
  const [waive, setWaive] = useState(false)

  const read = (first: boolean) =>
    load.run(async () => {
      const v = await client.getBackups()
      setView(v)
      if (first) setPicked(initialPicked(v))
    })

  useEffect(() => {
    void read(true)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const pick = (p: ProviderId, on: boolean) => {
    const next = new Set(picked)
    if (on) next.add(p)
    else next.delete(p)
    setPicked(next)
  }

  const turnOn = () =>
    save.run(async () => {
      if (!view) return
      const v = await client.backupsApply({ automatic: true, agents: agentsToSend(view, picked) })
      setView(v)
      setTurnedOn(true)
    })

  const page = view
    ? backupsPage({ automatic: view.automatic, existing: view.existing, kitNeeded: view.emergency_kit_needed, pressedTurnOn: turnedOn })
    : null
  const onRef = useReveal<HTMLDivElement>(turnedOn && !!view && page?.mode === 'on')
  const missingProvider = view ? [...picked].some((p) => !agentFor(view, p)) : false
  const provenNow = kitProven || !!view?.kit_proven
  const canNext = !!page && (!page.kitRequired || provenNow || waive)

  // Continue always records the choice with the engine, which marks the step
  // done or skipped; without that it refuses to move on. It sends what Home
  // Assistant already has, so it never turns backups on by itself.
  const beforeNext = async () => {
    if (!view || !page) return false
    if (page.kitRequired && !provenNow && waive) {
      // the one deliberate way out is written down before the step finishes
      const w = await save.run(() => client.kitWaive({ understood: true }))
      if (!w) return false
    }
    const agents = turnedOn ? agentsToSend(view, picked) : page.mode === 'offer' ? [] : view.agents.filter((a) => a.selected).map((a) => a.id)
    const req: BackupsApplyRequest = { automatic: page.sendAutomatic, agents }
    const v = await save.run(() => client.backupsApply(req))
    if (!v) return false
    setView(v)
    return true
  }

  const copies = view
    ? [t('ui.backups.copy_local'), ...[...picked].map((p) => t(`ui.backups.provider.${p}`))].join(', ')
    : ''

  return (
    <StepFrame
      lead={<p>{t(page?.mode === 'existing' ? 'ui.backups.lead_existing' : 'ui.backups.lead')}</p>}
      canNext={canNext}
      quietNext={page?.mode === 'offer'}
      hintKey={page?.hintKey}
      beforeNext={beforeNext}
      engineGate={false}
      nextKey={page?.nextKey}
    >
      {load.busy && !view && (
        <p className="status-line" role="status">
          <Spinner />
          {t('ui.backups.loading')}
        </p>
      )}
      <ErrorNotice error={load.error} onRetry={() => void read(!view)} readOnly />

      {view && page?.mode === 'existing' && (
        <div className={`notice ${view.automatic ? 'notice-ok' : 'notice-info'}`}>
          {view.automatic ? <Check className="notice-icon" /> : <Info className="notice-icon" />}
          <div className="notice-body">
            {/* Never say backups are on unless Home Assistant says so. */}
            <p className="notice-title">{t(view.automatic ? 'ui.backups.existing' : 'ui.backups.existing_off')}</p>
            {view.automatic && view.schedule && <p>{t('ui.backups.schedule', { schedule: view.schedule })}</p>}
            <p>{t('ui.backups.existing_note')}</p>
            <LinkOut link="backup_settings" titleKey="ui.backups.settings_link" descKey="ui.backups.settings_desc" />
          </div>
        </div>
      )}

      {view && page?.mode === 'offer' && (
        <>
          <OffsiteChoice view={view} picked={picked} onPick={pick} onRecheck={() => void read(false)} checking={load.busy} />
          <section className="block" aria-labelledby="b-will">
            <h2 id="b-will">{t('ui.backups.will_heading')}</h2>
            <ul className="marked">
              <li><ChangeMark /><span>{t('ui.backups.will.daily')}</span></li>
              <li><ChangeMark /><span>{t('ui.backups.will.encrypt_short')}</span></li>
              <li><ChangeMark /><span>{t('ui.backups.will.copies', { copies })}</span></li>
              <li><ChangeMark /><span>{tn('ui.backups.will.keep_short', BACKUP_COPIES_KEPT, { copies: BACKUP_COPIES_KEPT })}</span></li>
            </ul>
            <Fold title={t('ui.common.details')}>
              <p>{t('ui.backups.will.encrypt')}</p>
              <p>{tn('ui.backups.will.keep', BACKUP_COPIES_KEPT, { copies: BACKUP_COPIES_KEPT })}</p>
              <p>{t('ui.backups.off_note')}</p>
            </Fold>
            <p>{t('ui.backups.off_short')}</p>
            <div className="actions">
              {missingProvider && <p className="nav-hint" id="turnon-hint">{t('ui.backups.hint_provider')}</p>}
              <button
                type="button"
                className="btn primary"
                onClick={() => void turnOn()}
                disabled={save.busy || missingProvider}
                aria-describedby={missingProvider ? 'turnon-hint' : undefined}
              >
                {save.busy && <Spinner />}
                {t('ui.backups.turn_on')}
              </button>
            </div>
          </section>
        </>
      )}

      {view && page?.mode === 'on' && (
        <div role="status" className="notice notice-ok" ref={onRef}>
          <Check className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.backups.turned_on')}</p>
            {view.schedule && <p>{t('ui.backups.schedule', { schedule: view.schedule })}</p>}
          </div>
        </div>
      )}

      {view && (page?.mode === 'existing' || page?.mode === 'on') && (
        <BackupPlaces view={view} onRecheck={() => void read(false)} checking={load.busy} />
      )}

      {page?.showKit && view?.emergency_kit_needed && (
        <KitProof proven={provenNow} onProven={() => setKitProven(true)} waive={waive} onWaive={setWaive} />
      )}
      {/* proven, or waived earlier: the confirmation, or the warning again, never nothing */}
      {view && !view.emergency_kit_needed && view.encrypted && <KitWarning proven={provenNow} onProven={() => setKitProven(true)} />}
      <ErrorNotice error={save.error} />
    </StepFrame>
  )
}
