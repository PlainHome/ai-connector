// One device in the share list: a closed fold with its name, how many entries it has
// and how many are picked, "all / none" beside it, the ordinary entries inside, and a
// second closed fold for the diagnostic and configuration ones.
import type { ExposeDevice } from '../api/types.ts'
import { tickable, tickedIn, untickable } from '../expose.ts'
import { useI18n } from '../i18n.ts'
import ExposeEntry from './ExposeEntry.tsx'
import Fold from './Fold.tsx'

interface Props {
  device: ExposeDevice
  selected: Set<string>
  onToggle: (ids: string[], on: boolean) => void
  /** Open it (the search found something inside). */
  force: boolean
  /** The locks and alarms group: "all" is not offered. */
  locks?: boolean
}

export default function ExposeDeviceFold({ device: d, selected, onToggle, force, locks = false }: Props) {
  const { t, tn } = useI18n()
  const name = d.name || t('ui.expose.unnamed_device')
  const all = [...d.entities, ...d.more]
  const free = all.filter((e) => !e.exposed)
  const one = (id: string, on: boolean) => onToggle([id], on)
  const tools = free.length > 0 && (
    <>
      {!locks && tickable(d.entities).length > 0 && (
        <button type="button" className="btn tiny ghost" onClick={() => onToggle(tickable(d.entities), true)}>
          {t('ui.connect.select_all')}
          <span className="sr-only">{t('ui.expose.of_device', { device: name })}</span>
        </button>
      )}
      <button type="button" className="btn tiny ghost" onClick={() => onToggle(untickable(d), false)}>
        {t('ui.connect.select_none')}
        <span className="sr-only">{t('ui.expose.of_device', { device: name })}</span>
      </button>
    </>
  )
  return (
    <Fold
      className="device"
      title={name}
      status={tn('ui.expose.device_status', all.length, { n: all.length, ticked: tickedIn(all, selected) })}
      tools={tools}
      forceOpen={force}
    >
      <ul className="entity-grid">
        {d.entities.map((e) => (
          <ExposeEntry key={e.entity_id} entity={e} checked={selected.has(e.entity_id)} onToggle={one} marked={!locks} />
        ))}
      </ul>
      {d.more.length > 0 && (
        <Fold className="more" title={t('ui.expose.more', { n: d.more.length })} forceOpen={force}>
          <p className="field-hint">{t('ui.expose.more_note')}</p>
          <ul className="entity-grid">
            {d.more.map((e) => (
              <ExposeEntry key={e.entity_id} entity={e} checked={selected.has(e.entity_id)} onToggle={one} marked={!locks} />
            ))}
          </ul>
        </Fold>
      )}
    </Fold>
  )
}
