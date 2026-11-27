// One entry in the share list: a checkbox named by the entry and its device, a few
// plain words about what an assistant could do with it, and a mark where it needs care.
import type { ExposeEntity } from '../api/types.ts'
import { useI18n } from '../i18n.ts'
import { Alert } from './Icons.tsx'

interface Props {
  entity: ExposeEntity
  checked: boolean
  onToggle: (id: string, on: boolean) => void
  /** Inside the locks and alarms group the group's own warning covers it, so no mark on each entry. */
  marked?: boolean
}

export default function ExposeEntry({ entity: e, checked, onToggle, marked = true }: Props) {
  const { t, has } = useI18n()
  const kindKey = `ui.expose.kind.${e.kind}`
  return (
    <li>
      <label className={`entity${e.exposed ? ' is-shared' : ''}`}>
        <input type="checkbox" checked={checked} disabled={e.exposed} onChange={(ev) => onToggle(e.entity_id, ev.target.checked)} />
        <span className="entity-text">
          <span className="entity-name">{e.name}</span>
          {e.device && <span className="sr-only">{t('ui.expose.of_device', { device: e.device })}</span>}{' '}
          <span className="entity-note">
            {has(kindKey) && t(kindKey)}
            {e.exposed && ` · ${t('ui.connect.already_shared')}`}
          </span>
          {marked && e.risky && !e.exposed && (
            <span className="entity-risk">
              <Alert />
              {t('ui.expose.needs_care')}
            </span>
          )}
        </span>
      </label>
    </li>
  )
}
