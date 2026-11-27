// Selection rules for the expose picker. Already shared entries stay shared;
// risky kinds are never pre-selected and need a confirmation; everything in the
// locks and alarms group needs the one confirmation of that group.
import type { ExposeDevice, ExposeEntity, ExposeGroup, ExposeRoom, ExposeView } from './api/types.ts'
import { useI18n } from './i18n.ts'

/** The confirmation key of the locks and alarms group (the others are kinds: "switch", "scene", ...). */
export const LOCKS = 'locks'

interface Indexed {
  entity: ExposeEntity
  inLocks: boolean
}

const indexes = new WeakMap<ExposeView, Map<string, Indexed>>()

/** Every entry of the view by id, and whether it sits in the locks and alarms group. */
function indexOf(view: ExposeView): Map<string, Indexed> {
  let m = indexes.get(view)
  if (m) return m
  m = new Map()
  const add = (es: ExposeEntity[], inLocks: boolean) => es.forEach((entity) => m!.set(entity.entity_id, { entity, inLocks }))
  const dev = (d: ExposeDevice, inLocks: boolean) => {
    add(d.entities, inLocks)
    add(d.more, inLocks)
  }
  add(view.shared, false)
  view.rooms.forEach((r) => r.devices.forEach((d) => dev(d, false)))
  view.other.forEach((g) => add(g.entities, false))
  view.locks.devices.forEach((d) => dev(d, true))
  add(view.locks.loose, true)
  indexes.set(view, m)
  return m
}

/** How many entries the view offers, shared ones included. */
export function totalEntries(view: ExposeView): number {
  return indexOf(view).size
}

/** What is ticked when the page opens: what is shared already, and what the engine pre-ticked (never a risky kind, never the locks group). */
export function initialSelection(view: ExposeView): Set<string> {
  const out = new Set<string>()
  for (const [id, { entity, inLocks }] of indexOf(view)) {
    if (entity.exposed || (entity.preselected && !entity.risky && !inLocks)) out.add(id)
  }
  return out
}

export function alreadyShared(view: ExposeView, id: string): boolean {
  return indexOf(view).get(id)?.entity.exposed === true
}

/** Entries picked that are not shared yet. */
function picked(view: ExposeView, selected: Set<string>): Indexed[] {
  const out: Indexed[] = []
  for (const id of selected) {
    const x = indexOf(view).get(id)
    if (x && !x.entity.exposed) out.push(x)
  }
  return out
}

/** The confirmations the picks need: LOCKS for anything picked in the locks group, else the kind of a risky entry. */
export function confirmKeys(view: ExposeView, selected: Set<string>): string[] {
  const keys = new Set<string>()
  for (const { entity, inLocks } of picked(view, selected)) {
    if (inLocks) keys.add(LOCKS)
    else if (entity.risky) keys.add(entity.domain)
  }
  return [...keys].sort()
}

export function unconfirmed(view: ExposeView, selected: Set<string>, confirmed: Set<string>): string[] {
  return confirmKeys(view, selected).filter((k) => !confirmed.has(k))
}

/** The kinds to send as confirm_risky: every risky kind that is picked, once its confirmation is given. */
export function riskyToSend(view: ExposeView, selected: Set<string>, confirmed: Set<string>): string[] {
  const out = new Set<string>()
  for (const { entity, inLocks } of picked(view, selected)) {
    if (entity.risky && confirmed.has(inLocks ? LOCKS : entity.domain)) out.add(entity.domain)
  }
  return [...out].sort()
}

/** How many of these are ticked. */
export function tickedIn(es: ExposeEntity[], selected: Set<string>): number {
  let n = 0
  for (const e of es) if (selected.has(e.entity_id)) n++
  return n
}

/** What "all" ticks on a device: the entries not shared yet that are not marked as needing care. */
export function tickable(es: ExposeEntity[]): string[] {
  return es.filter((e) => !e.exposed && !e.risky).map((e) => e.entity_id)
}

/** Every entry of the device that can be ticked, for "none". */
export function untickable(d: ExposeDevice): string[] {
  return [...d.entities, ...d.more].filter((e) => !e.exposed).map((e) => e.entity_id)
}

const norm = (s: string) => s.trim().toLocaleLowerCase()

/** The view reduced to what the search finds, by name of device, room or entry. A device that matches keeps all its entries. */
export function filterView(view: ExposeView, query: string): ExposeView {
  const q = norm(query)
  if (!q) return view
  const hit = (s: string | undefined) => !!s && norm(s).includes(q)
  const ents = (es: ExposeEntity[]) => es.filter((e) => hit(e.name))
  const device = (d: ExposeDevice, whole = false): ExposeDevice | null => {
    if (whole || hit(d.name)) return d
    const entities = ents(d.entities)
    const more = ents(d.more)
    return entities.length + more.length > 0 ? { ...d, entities, more } : null
  }
  const devices = (ds: ExposeDevice[], whole = false) => ds.flatMap((d) => device(d, whole) ?? [])
  const rooms: ExposeRoom[] = view.rooms.flatMap((r) => {
    const ds = devices(r.devices, hit(r.name))
    return ds.length > 0 ? [{ ...r, devices: ds }] : []
  })
  const other: ExposeGroup[] = view.other.flatMap((g) => {
    const es = ents(g.entities)
    return es.length > 0 ? [{ ...g, entities: es }] : []
  })
  return { shared: ents(view.shared), rooms, other, locks: { devices: devices(view.locks.devices), loose: ents(view.locks.loose) } }
}

/** True when the search left nothing. */
export function isEmptyView(view: ExposeView): boolean {
  return indexOf(view).size === 0
}

/** A domain id as words, for a kind the catalogue has no name for: "air_quality" -> "Air quality". */
export function humanise(domain: string): string {
  const words = domain.replace(/_/g, ' ').trim()
  return words ? words[0].toUpperCase() + words.slice(1) : ''
}

/** The kind's name in the user's language, or the humanised domain when there is none. */
export function useDomainName(): (domain: string) => string {
  const { t, has } = useI18n()
  return (d) => (has(`ui.domain.${d}`) ? t(`ui.domain.${d}`) : humanise(d))
}
