import { describe, expect, it } from 'vitest'
import type { ExposeEntity, ExposeView } from './api/types.ts'
import { confirmKeys, filterView, humanise, initialSelection, LOCKS, riskyToSend, tickable, totalEntries, unconfirmed } from './expose.ts'

const ent = (id: string, name: string, o: Partial<ExposeEntity> = {}): ExposeEntity => ({
  entity_id: id, name, domain: id.split('.')[0], kind: 'read', exposed: false, preselected: false, ...o,
})
const view: ExposeView = {
  shared: [ent('light.a', 'Lamp A', { exposed: true })],
  rooms: [{ id: 'k', name: 'Kitchen', devices: [{ id: 'd1', name: 'Fridge', entities: [ent('sensor.t', 'Temp', { preselected: true }), ent('switch.p', 'Plug', { risky: true })], more: [ent('sensor.s', 'Signal', { diagnostic: true })] }] }],
  other: [{ domain: 'scene', risky: true, entities: [ent('scene.film', 'Film', { risky: true })] }],
  locks: { devices: [{ id: 'd2', name: 'Door', entities: [ent('lock.door', 'Door lock', { risky: true }), ent('sensor.act', 'Actuator', { preselected: true })], more: [] }], loose: [ent('alarm_control_panel.h', 'Alarm', { risky: true })] },
}

describe('selection rules', () => {
  it('ticks what is shared and what the engine picked, never risky entries and never the locks group', () => {
    expect([...initialSelection(view)].sort()).toEqual(['light.a', 'sensor.t'])
    expect(totalEntries(view)).toBe(8)
  })
  it('asks the locks group for one confirmation, and a risky kind for its own', () => {
    expect(confirmKeys(view, new Set(['sensor.t', 'light.a']))).toEqual([])
    expect(confirmKeys(view, new Set(['sensor.act']))).toEqual([LOCKS]) // a plain sensor in the group counts
    expect(confirmKeys(view, new Set(['switch.p', 'scene.film', 'sensor.act']))).toEqual([LOCKS, 'scene', 'switch'].sort())
    expect(unconfirmed(view, new Set(['switch.p', 'sensor.act']), new Set(['switch']))).toEqual([LOCKS])
  })
  it('sends the risky kinds that are picked and confirmed, and only those', () => {
    const picks = new Set(['switch.p', 'lock.door', 'sensor.act'])
    expect(riskyToSend(view, picks, new Set([LOCKS, 'switch']))).toEqual(['lock', 'switch'])
    expect(riskyToSend(view, picks, new Set(['switch']))).toEqual(['switch'])
    expect(riskyToSend(view, new Set(['sensor.act']), new Set([LOCKS]))).toEqual([]) // nothing risky picked
  })
  it('"all" leaves out what is shared and what needs care', () => {
    expect(tickable(view.rooms[0].devices[0].entities)).toEqual(['sensor.t'])
  })
})

describe('search', () => {
  it('returns the same view for an empty query', () => {
    expect(filterView(view, '  ')).toBe(view)
  })
  it('finds entries by name and keeps their device', () => {
    const v = filterView(view, 'signal')
    expect(v.rooms).toHaveLength(1)
    expect(v.rooms[0].devices[0].entities).toEqual([])
    expect(v.rooms[0].devices[0].more.map((e) => e.name)).toEqual(['Signal'])
    expect(v.other).toEqual([])
    expect(v.locks.devices).toEqual([])
  })
  it('a matching device or room keeps all of its entries; case does not matter', () => {
    expect(filterView(view, 'FRIDGE').rooms[0].devices[0].entities).toHaveLength(2)
    expect(filterView(view, 'kitchen').rooms[0].devices[0].more).toHaveLength(1)
    expect(filterView(view, 'door').locks.devices[0].entities).toHaveLength(2)
  })
  it('keeps the locks group apart: a search for a lock part stays in it', () => {
    const v = filterView(view, 'actuator')
    expect(v.rooms).toEqual([])
    expect(v.locks.devices[0].entities.map((e) => e.name)).toEqual(['Actuator'])
    expect(filterView(view, 'alarm').locks.loose).toHaveLength(1)
  })
})

describe('humanise', () => {
  it('turns a domain id into words', () => {
    expect(humanise('air_quality')).toBe('Air quality')
    expect(humanise('device_tracker')).toBe('Device tracker')
    expect(humanise('stt')).toBe('Stt')
    expect(humanise('')).toBe('')
  })
})
