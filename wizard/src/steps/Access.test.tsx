import { act, fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, FACTS_OS, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const next = () => screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement
const full = () => screen.getByLabelText(T('ui.access.full.title')) as HTMLInputElement

describe('Access', () => {
  it('says both halves of Control plainly and gates on a choice', async () => {
    await renderApp(fakeClient(makeState('access', { facts: FACTS_OS })))
    // in view: three short lines per level; the long texts are behind Details
    for (const row of ['can', 'risk', 'stop']) expect(screen.getAllByText(T(`ui.access.control.short_${row}`)).length).toBeGreaterThan(0)
    expect(screen.queryByText(T('ui.access.control.scope'))).toBeNull()
    openFolds()
    expect(screen.getByText(T('ui.access.control.scope'))).toBeTruthy()
    expect(screen.getByText(T('ui.access.control.token'))).toBeTruthy()
    expect(next().disabled).toBe(true)
    fireEvent.click(screen.getByLabelText(T('ui.access.control.title')))
    expect(next().disabled).toBe(false)
  })

  it('the tick for Full is described by the visible Risk line, and by nothing else', async () => {
    await renderApp(fakeClient(makeState('access', { facts: FACTS_OS })))
    fireEvent.click(full())
    const tick = screen.getByLabelText(T('ui.access.full.confirm'))
    const ids = (tick.getAttribute('aria-describedby') ?? '').split(/\s+/).filter(Boolean)
    expect(ids.length).toBeGreaterThan(0)
    const text = ids.map((id) => document.getElementById(id)?.textContent ?? '').join(' ')
    expect(text).toContain(T('ui.access.full.short_risk'))
    expect(text).toContain(T('ui.access.full.short_keys'))
    expect(text).not.toContain(T('ui.access.full.short_can'))
    expect(text).not.toContain(T('ui.access.full.short_stop'))
    // and what it points at is on screen, not folded away
    expect(document.getElementById(ids[0])?.closest('details')).toBeNull()
  })

  it('the risk that the keys sit in plain files, and what stays after Undo, are in view at the Full card', async () => {
    await renderApp(fakeClient(makeState('access', { facts: FACTS_OS })))
    const card = screen.getByLabelText(T('ui.access.full.title')).closest('.level') as HTMLElement
    for (const k of ['short_keys', 'short_stop']) {
      const el = within(card).getByText(T(`ui.access.full.${k}`))
      expect(el.closest('details')).toBeNull()
    }
    expect(T('ui.access.full.short_stop')).toMatch(/passwords file/)
  })

  it('with Full helper in place the page says that Control does not take it away, and how to go back', async () => {
    const entry: JournalEntry = { id: 'p1', time: '2026-11-21T10:00:00Z', kind: 'profile', target: 'p', text: 'x', params: { address: BASE, name: 'p' }, undone: false }
    const c = fakeClient(makeState('access', { facts: FACTS_OS, base_url: BASE }))
    c.getJournal.mockResolvedValue({ entries: [entry] })
    await renderApp(c)
    const note = await screen.findByText(T('ui.access.full_in_place', { step: T('step.access.title') }))
    expect(note.closest('details')).toBeNull()
    expect(T('ui.access.full_in_place', { step: T('step.access.title') })).toMatch(/Undo on the last page.*step "Choose access level".*narrow window/)
    // without Full in place there is no such sentence
    document.body.innerHTML = ''
    await renderApp(fakeClient(makeState('access', { facts: FACTS_OS, base_url: BASE })))
    await screen.findByText(T('ui.access.control.title'))
    expect(screen.queryByText(T('ui.access.full_in_place', { step: T('step.access.title') }))).toBeNull()
  })

  it('Full is disabled without a Supervisor, with the reason shown', async () => {
    await renderApp(fakeClient(makeState('access', { facts: { ...FACTS_OS, has_supervisor: false } })))
    expect(full().disabled).toBe(true)
    expect(screen.getByText(T('ui.access.full.needs_os'))).toBeTruthy()
  })

  it('Full is disabled when the facts are not known', async () => {
    await renderApp(fakeClient(makeState('access')))
    expect(full().disabled).toBe(true)
    expect(screen.getByText(T('ui.access.full.needs_os'))).toBeTruthy()
  })

  it('with a Supervisor Full is enabled, shows its three short lines (five rows behind Details), and Continue waits for the tick', async () => {
    await renderApp(fakeClient(makeState('access', { facts: FACTS_OS })))
    expect(full().disabled).toBe(false)
    expect(screen.queryByText(T('ui.access.full.needs_os'))).toBeNull()
    for (const k of ['can', 'risk', 'keys', 'stop']) expect(screen.getAllByText(T(`ui.access.full.short_${k}`)).length).toBeGreaterThan(0)
    openFolds()
    for (const k of ['can', 'scope', 'token', 'wrong', 'stop']) expect(screen.getByText(T(`ui.access.full.${k}`))).toBeTruthy()
    expect(screen.queryByLabelText(T('ui.access.full.confirm'))).toBeNull()
    fireEvent.click(full())
    expect(next().disabled).toBe(true)
    expect(screen.getByText(T('ui.access.hint_confirm'))).toBeTruthy()
    fireEvent.click(screen.getByLabelText(T('ui.access.full.confirm')))
    expect(next().disabled).toBe(false)
    fireEvent.click(screen.getByLabelText(T('ui.access.full.confirm')))
    expect(next().disabled).toBe(true)
  })

  it('going back to Control drops the tick', async () => {
    await renderApp(fakeClient(makeState('access', { facts: FACTS_OS })))
    fireEvent.click(full())
    fireEvent.click(screen.getByLabelText(T('ui.access.full.confirm')))
    fireEvent.click(screen.getByLabelText(T('ui.access.control.title')))
    expect(next().disabled).toBe(false)
    fireEvent.click(full())
    expect((screen.getByLabelText(T('ui.access.full.confirm')) as HTMLInputElement).checked).toBe(false)
    expect(next().disabled).toBe(true)
  })

  it('Full chosen and ticked, then facts lose the Supervisor: nothing is chosen and Continue is off', async () => {
    const c = fakeClient(makeState('access', { facts: FACTS_OS }))
    await renderApp(c)
    fireEvent.click(full())
    fireEvent.click(screen.getByLabelText(T('ui.access.full.confirm')))
    expect(next().disabled).toBe(false)
    act(() => c.emit.state(makeState('access', { facts: { ...FACTS_OS, has_supervisor: false } })))
    await screen.findByText(T('ui.access.full.needs_os'))
    expect(full().disabled).toBe(true)
    expect(full().checked).toBe(false)
    expect((screen.getByLabelText(T('ui.access.control.title')) as HTMLInputElement).checked).toBe(false)
    expect(next().disabled).toBe(true)
  })

  it('shows all three example sentences behind Details of each level card, from the Done page keys, and the Control hint', async () => {
    await renderApp(fakeClient(makeState('access', { facts: FACTS_OS })))
    openFolds()
    const card = (title: string) => screen.getByLabelText(title).closest('.level') as HTMLElement
    const c = within(card(T('ui.access.control.title')))
    const f = within(card(T('ui.access.full.title')))
    for (const n of [1, 2, 3]) {
      expect(c.getByText(T(`ui.done.control.${n}`))).toBeTruthy()
      expect(f.queryByText(T(`ui.done.control.${n}`))).toBeNull()
      expect(f.getByText(T(`ui.done.full.${n}`))).toBeTruthy()
      expect(c.queryByText(T(`ui.done.full.${n}`))).toBeNull()
    }
    expect(screen.getByText(T('ui.access.control.not_sure'))).toBeTruthy()
    expect(c.getByText(T('ui.access.control.move_up'))).toBeTruthy()
  })

  it('without a Supervisor the move-up hint is not shown', async () => {
    await renderApp(fakeClient(makeState('access', { facts: { ...FACTS_OS, has_supervisor: false } })))
    expect(screen.queryByText(T('ui.access.control.not_sure'))).toBeNull()
  })

  it('the Full examples stay readable inside the switched-off Full choice', async () => {
    await renderApp(fakeClient(makeState('access', { facts: { ...FACTS_OS, has_supervisor: false } })))
    openFolds()
    const ex = screen.getByText(T('ui.done.full.1'))
    expect(ex.closest('.level')?.classList.contains('is-unavailable')).toBe(true)
  })
})
