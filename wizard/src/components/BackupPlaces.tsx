// Where Home Assistant keeps the automatic backups, from its own settings. When the only place is
// Home Assistant itself, a warning with the same off-site choices as the rest of the page, as
// links only: this page changes nothing in settings that exist. After the person has added a
// place in Home Assistant, "Check again" reads the list again.
import type { BackupLocation, BackupsView } from '../api/types.ts'
import { PROVIDERS } from '../backups.ts'
import { useI18n } from '../i18n.ts'
import { Alert, Check, Refresh, Spinner } from './Icons.tsx'
import LinkOut from './LinkOut.tsx'

interface Props {
  view: BackupsView
  onRecheck: () => void
  checking: boolean
}

export default function BackupPlaces({ view, onRecheck, checking }: Props) {
  const { t } = useI18n()
  if (view.locations.length === 0) return null
  const say = (l: BackupLocation) => t(`ui.backups.place.${l.kind}`, { name: l.name })
  const outside = view.locations.filter((l) => l.kind !== 'local' && l.available)
  const unreachable = view.locations.filter((l) => !l.available)
  const named = (l: BackupLocation) => (l.kind === 'network' || l.kind === 'other' ? l.name : t(`ui.backups.place.${l.kind}`, { name: l.name }))
  return (
    <section className="block backup-places" aria-labelledby="b-places">
      <h2 id="b-places">{t('ui.backups.places_heading')}</h2>
      <ul className="marked">
        {view.locations.map((l) => (
          <li key={l.id}>
            {say(l)}
            {!l.available && <span className="field-hint"> {t('ui.backups.place.unreachable')}</span>}
          </li>
        ))}
      </ul>
      {view.where === 'local_only' && (
        <div className="notice notice-warn" role="alert">
          <Alert className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.backups.only_local')}</p>
            {unreachable.length > 0 && <p>{t('ui.backups.unreachable_warn', { places: unreachable.map(named).join(', ') })}</p>}
            <p>{t('ui.backups.only_local_do')}</p>
            {PROVIDERS.map((p) => (
              <LinkOut key={p.id} link={p.link} titleKey={`ui.backups.provider.${p.id}.link`} descKey={`ui.backups.provider.${p.id}.link_desc`} />
            ))}
            <button type="button" className="btn small" onClick={onRecheck} disabled={checking}>
              {checking ? <Spinner /> : <Refresh />}
              {t('ui.common.check_again')}
            </button>
          </div>
        </div>
      )}
      {view.where === 'outside' && (
        <div className="notice notice-ok">
          <Check className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.backups.kept_elsewhere', { places: outside.map(named).join(', ') })}</p>
          </div>
        </div>
      )}
      <p className="field-hint">{t('ui.backups.other_apps_note')}</p>
    </section>
  )
}
