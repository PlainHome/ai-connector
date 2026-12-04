// Undo stays with the connected Home Assistant (Windows proof step 3, Done-page half): the count and the
// "Undo everything" button cover only entries made for the connected address; another address's entries show the
// "belongs to another Home Assistant" state before any click; with only those, there is no undo button and the
// page does not say "your changes are undone".
import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const OTHER = 'http://192.0.2.77:8123'

const entry = (id: string, address: string | undefined, kind = 'token'): JournalEntry => ({
  id, time: '2026-11-22T10:00:00Z', kind, target: `t-${id}`, text: 'test.engine.journal.token',
  params: address === undefined ? { name: id } : { name: id, address }, undone: false,
})

const otherText = (address: string) => T('engine.undo_other_host', { address })

describe('Done page, undo stays with the connected Home Assistant', () => {
  it('counts only the connected one, and shows the other as left alone before any click', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [entry('mine', BASE), entry('theirs', OTHER), entry('theirs2', OTHER, 'ssh_key')] })
    await renderApp(c)
    openFolds()
    expect(await screen.findAllByText(otherText(OTHER))).toHaveLength(2)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    expect(screen.getByText(T('ui.done.undo_confirm.one', { n: 1 }))).toBeTruthy()
    expect(screen.queryByText(T('ui.done.undo_confirm.other', { n: 3 }))).toBeNull()
    expect(screen.queryByText(T('ui.done.undo_confirm.other', { n: 2 }))).toBeNull()
  })

  it('with only another address\'s entries: no "Undo everything" and no "undone" heading', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [entry('theirs', OTHER), entry('theirs2', OTHER, 'ssh_key')] })
    await renderApp(c)
    openFolds()
    expect((await screen.findAllByText(otherText(OTHER))).length).toBe(2)
    expect(screen.queryByRole('button', { name: T('ui.done.undo_button') })).toBeNull()
    expect(screen.queryByRole('heading', { name: T('ui.done.heading_undone') })).toBeNull()
    expect(screen.getByRole('heading', { level: 1, name: T('ui.done.heading') })).toBeTruthy()
  })

  it('an entry with no address (older version) counts as the connected one', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [entry('old', undefined), entry('theirs', OTHER)] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    expect(screen.getByText(T('ui.done.undo_confirm.one', { n: 1 }))).toBeTruthy()
  })
})
