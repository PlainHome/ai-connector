// Off-site copy: OneDrive, Google Drive, both or none. A provider that is not
// added in Home Assistant yet gets a link to add it and a "check again".
import type { BackupsView } from '../api/types.ts'
import { agentFor, PROVIDERS, type ProviderId } from '../backups.ts'
import { useI18n } from '../i18n.ts'
import { Check, Cloud, Refresh, Spinner } from './Icons.tsx'
import LinkOut from './LinkOut.tsx'

interface Props {
  view: BackupsView
  picked: Set<ProviderId>
  onPick: (p: ProviderId, on: boolean) => void
  onRecheck: () => void
  checking: boolean
  disabled?: boolean
}

export default function OffsiteChoice({ view, picked, onPick, onRecheck, checking, disabled }: Props) {
  const { t } = useI18n()
  return (
    <fieldset className="plain-fieldset offsite">
      <legend className="h2-like">{t('ui.backups.offsite_heading')}</legend>
      <p>{t('ui.backups.offsite_intro')}</p>
      <ul className="choice-list">
        {PROVIDERS.map((p) => {
          const agent = agentFor(view, p.id)
          const on = picked.has(p.id)
          const id = `offsite-${p.id}`
          return (
            <li key={p.id} className={`choice is-pickable${on ? ' is-picked' : ''}`}>
              <input type="checkbox" id={id} checked={on} disabled={disabled} onChange={(e) => onPick(p.id, e.target.checked)} />
              <span className="choice-text">
                <label htmlFor={id} className="choice-title">
                  <Cloud />
                  {t(`ui.backups.provider.${p.id}`)}
                  {agent && <span className="tag tag-ok">{t('ui.backups.provider_ready')}</span>}
                </label>
                <span className="choice-sub">{t(`ui.backups.provider.${p.id}.about`)}</span>
                {on && agent && (
                  <span className="choice-sub ok-line">
                    <Check />
                    {t('ui.backups.provider_found', { name: agent.name })}
                  </span>
                )}
                {on && !agent && (
                  <span className="offsite-add">
                    <LinkOut link={p.link} titleKey={`ui.backups.provider.${p.id}.link`} descKey={`ui.backups.provider.${p.id}.link_desc`}>
                      <button type="button" className="btn small" onClick={onRecheck} disabled={checking}>
                        {checking ? <Spinner /> : <Refresh />}
                        {t('ui.common.check_again')}
                      </button>
                    </LinkOut>
                  </span>
                )}
              </span>
            </li>
          )
        })}
      </ul>
      {picked.size === 0 && <p className="field-hint">{t('ui.backups.offsite_none')}</p>}
    </fieldset>
  )
}
