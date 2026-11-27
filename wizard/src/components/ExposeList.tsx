// The share list of the Connect page: a search box and the running total, then
//  1. what is already shared,
//  2. rooms, and in each room its devices (one closed fold per device), then the entries without a device, by kind,
//  3. last and set apart: locks and alarms, with whole devices.
// Nothing here changes a pick by itself except the buttons the person presses.
import { useDeferredValue, useState } from 'react'
import type { ExposeEntity, ExposeView } from '../api/types.ts'
import { confirmKeys, filterView, isEmptyView, LOCKS, tickable, tickedIn, totalEntries, useDomainName } from '../expose.ts'
import { useI18n } from '../i18n.ts'
import ExposeDeviceFold from './ExposeDeviceFold.tsx'
import ExposeEntry from './ExposeEntry.tsx'
import Fold from './Fold.tsx'
import { Alert } from './Icons.tsx'

interface Props {
  view: ExposeView
  selected: Set<string>
  confirmed: Set<string>
  onToggle: (ids: string[], on: boolean) => void
  onConfirm: (key: string, on: boolean) => void
}

export default function ExposeList({ view, selected, confirmed, onToggle, onConfirm }: Props) {
  const { t, tn, has } = useI18n()
  const domainName = useDomainName()
  const [query, setQuery] = useState('')
  const deferred = useDeferredValue(query)
  const searching = deferred.trim() !== ''
  const shown = filterView(view, deferred)
  const one = (id: string, on: boolean) => onToggle([id], on)
  const keys = confirmKeys(view, selected)
  const riskOf = (domain: string) => (has(`ui.risk.${domain}`) ? t(`ui.risk.${domain}`) : t('ui.risk.generic'))
  const entry = (e: ExposeEntity, marked = true) => <ExposeEntry key={e.entity_id} entity={e} checked={selected.has(e.entity_id)} onToggle={one} marked={marked} />

  // Risky kinds that are already shared: said once per kind, with what an assistant could do.
  const sharedRisky = [...new Set(shown.shared.filter((e) => e.risky).map((e) => e.domain))]
  const lockCount = shown.locks.loose.length + shown.locks.devices.reduce((n, d) => n + d.entities.length + d.more.length, 0)
  const lockConfirmed = confirmed.has(LOCKS)
  const nothing = searching && isEmptyView(shown)
  const total = totalEntries(view)

  return (
    <div className="expose">
      <p className="expose-total" role="status">
        {t('ui.expose.total', { n: selected.size, total })}
      </p>
      <div className="expose-search">
        <label htmlFor="expose-q">{t('ui.expose.search_label')}</label>
        <input
          id="expose-q"
          type="search"
          value={query}
          placeholder={t('ui.expose.search_placeholder')}
          autoComplete="off"
          onChange={(e) => setQuery(e.target.value)}
        />
      </div>
      {nothing && (
        <p role="status" className="aside-note">
          {t('ui.expose.search_none', { query: deferred.trim() })}
        </p>
      )}

      {shown.shared.length > 0 && (
        <Fold className="group" title={t('ui.expose.shared_heading')} status={tn('ui.expose.shared_count', shown.shared.length, { n: shown.shared.length })} forceOpen={searching}>
          <ul className="entity-grid">{shown.shared.map((e) => entry(e))}</ul>
          {sharedRisky.map((d) => (
            <p key={d} className="risk-warning">
              <Alert />
              <span>
                {t('ui.connect.risky_already', {
                  names: shown.shared.filter((e) => e.domain === d).map((e) => e.name).join(', '),
                  risk: riskOf(d),
                })}
              </span>
            </p>
          ))}
        </Fold>
      )}

      {shown.rooms.map((r) => (
        <section key={r.id || 'none'} className="room" aria-label={r.id ? r.name : t('ui.expose.no_room')}>
          <h3>{r.id ? r.name : t('ui.expose.no_room')}</h3>
          <div className="groups">
            {r.devices.map((d) => (
              <ExposeDeviceFold key={d.id} device={d} selected={selected} onToggle={onToggle} force={searching} />
            ))}
          </div>
        </section>
      ))}

      {shown.other.length > 0 && (
        <section className="room" aria-label={t('ui.expose.other_heading')}>
          <h3>{t('ui.expose.other_heading')}</h3>
          <div className="groups">
            {shown.other.map((g) => {
              const free = g.entities.filter((e) => !e.exposed)
              const name = domainName(g.domain)
              return (
                <Fold
                  key={g.domain}
                  className={`group${g.risky ? ' group-risky' : ''}`}
                  icon={g.risky ? <Alert className="group-icon" /> : undefined}
                  title={name}
                  status={t('ui.connect.group_picked', { n: tickedIn(g.entities, selected), total: g.entities.length })}
                  startOpen={g.entities.some((e) => selected.has(e.entity_id))}
                  forceOpen={searching}
                  tools={
                    !g.risky &&
                    free.length > 1 && (
                      <>
                        <button type="button" className="btn tiny ghost" onClick={() => onToggle(tickable(free), true)}>
                          {t('ui.connect.select_all')}
                          <span className="sr-only">{name}</span>
                        </button>
                        <button type="button" className="btn tiny ghost" onClick={() => onToggle(free.map((e) => e.entity_id), false)}>
                          {t('ui.connect.select_none')}
                          <span className="sr-only">{name}</span>
                        </button>
                      </>
                    )
                  }
                >
                  <ul className="entity-grid">{g.entities.map((e) => entry(e))}</ul>
                </Fold>
              )
            })}
          </div>
        </section>
      )}

      {lockCount > 0 && (
        <section className="locks-section" aria-labelledby="locks-h">
          <h3 id="locks-h">
            <Alert className="group-icon" />
            {t('ui.expose.locks_heading')}
          </h3>
          <p>{t('ui.expose.locks_intro')}</p>
          <div className="groups">
            {shown.locks.devices.map((d) => (
              <ExposeDeviceFold key={d.id} device={d} selected={selected} onToggle={onToggle} force={searching} locks />
            ))}
          </div>
          {shown.locks.loose.length > 0 && <ul className="entity-grid">{shown.locks.loose.map((e) => entry(e, false))}</ul>}
          {keys.includes(LOCKS) && (
            <label className={`confirm${lockConfirmed ? ' is-confirmed' : ''}`} htmlFor="confirm-locks">
              <input id="confirm-locks" type="checkbox" checked={lockConfirmed} onChange={(ev) => onConfirm(LOCKS, ev.target.checked)} />
              <span>{t('ui.expose.locks_confirm')}</span>
            </label>
          )}
        </section>
      )}

      {keys.some((k) => k !== LOCKS) && (
        <section className="confirms" aria-labelledby="confirms-h">
          <h3 id="confirms-h">{t('ui.expose.confirm_heading')}</h3>
          {keys
            .filter((k) => k !== LOCKS)
            .map((d) => (
              <label key={d} className={`confirm${confirmed.has(d) ? ' is-confirmed' : ''}`} htmlFor={`confirm-${d}`}>
                <input id={`confirm-${d}`} type="checkbox" checked={confirmed.has(d)} onChange={(ev) => onConfirm(d, ev.target.checked)} />
                <span>{t('ui.connect.risky_confirm', { risk: riskOf(d), kind: domainName(d) })}</span>
              </label>
            ))}
        </section>
      )}
    </div>
  )
}
