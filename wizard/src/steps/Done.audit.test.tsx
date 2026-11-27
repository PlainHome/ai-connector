// Independent tests for audit MED-08 (journal entries of another Home Assistant) and LOW-05 (invalid date).
import { cleanup, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import type { JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const OTHER = 'http://other.test:8123'
const at = '2026-11-21T10:00:00Z'
afterEach(() => cleanup())

const cfg = (id: string, address: string | null, over: Partial<JournalEntry> = {}): JournalEntry => ({
  id: `c-${id}`, time: at, kind: 'config_file', target: `/x/${id}`, text: 'test.engine.journal.token',
  params: { assistant_id: id, assistant: id, name: id, ...(address === null ? {} : { address }) }, undone: false, ...over,
})
const wd = (folder: string, address: string | null, id = 'w'): JournalEntry => ({
  id, time: at, kind: 'workdir', target: folder, text: 'test.engine.journal.token',
  params: { folder, name: id, ...(address === null ? {} : { address }) }, undone: false,
})
const profile = (address = BASE): JournalEntry => ({ id: 'p1', time: at, kind: 'profile', target: 'p', text: 'test.engine.journal.token', params: { address, name: 'p' }, undone: false })
const tried = (id: string, address: string | null): JournalEntry => ({
  id: `t-${id}`, time: '2026-11-22T08:00:00Z', kind: 'tried', target: id, text: 'test.engine.journal.token',
  params: { assistant_id: id, name: id, ...(address === null ? {} : { address }) }, undone: false,
})

async function open(entries: JournalEntry[], backups?: unknown) {
  const c = fakeClient(makeState('done', { base_url: BASE }))
  c.getJournal.mockResolvedValue({ entries })
  if (backups) c.getBackups.mockResolvedValue(backups as never)
  await renderApp(c)
  openFolds()
  await screen.findByRole('button', { name: T('ui.done.finish') })
  await waitFor(() => expect(c.getJournal).toHaveBeenCalled())
  // the page shows "nothing connected" until the journal has arrived: wait for its rows
  await waitFor(() => expect(document.querySelector('.journal > li')).not.toBeNull())
  openFolds()
  return c
}
const cards = () => Array.from(document.querySelectorAll('article.try-card')).map((a) => a.getAttribute('data-assistant'))

describe('audit MED-08: Done and the journal of another Home Assistant', () => {
  it('an assistant connected to another Home Assistant only is not claimed as connected; the generic restart line shows', async () => {
    await open([cfg('claude_code', OTHER)])
    expect(await screen.findByText(T('ui.done.restart_generic'))).toBeTruthy()
    expect(cards()).toEqual([])
  })
  it('of two assistants, only the one made for this address gets a card', async () => {
    await open([cfg('claude_code', OTHER), cfg('codex', BASE)])
    await screen.findByText(T('ui.try.heading'))
    expect(cards()).toEqual(['codex'])
  })
  it('guard: an older state file whose entries have no address still shows its assistant on the last page', async () => {
    await open([cfg('codex', null)])
    await screen.findByText(T('ui.try.heading'))
    expect(cards()).toEqual(['codex'])
    expect(screen.queryByText(T('ui.done.restart_generic'))).toBeNull()
  })
  it('guard: the same address with a trailing slash counts as the same', async () => {
    await open([cfg('codex', `${BASE}/`)])
    await screen.findByText(T('ui.try.heading'))
    expect(cards()).toEqual(['codex'])
  })
  it('the working folder of another Home Assistant is not shown as this one\'s', async () => {
    await open([profile(), wd('/other/folder-xyz', OTHER)])
    await screen.findByText(T('ui.done.restart_generic'))
    expect(screen.queryByText(T('ui.done.full_next', { folder: '/other/folder-xyz' }))).toBeNull()
    expect(screen.getByText(T('ui.done.full_next_nofolder'))).toBeTruthy()
  })
  it('guard: this address\'s working folder is shown (control run)', async () => {
    await open([profile(), wd('/mine/folder-abc', BASE)])
    await screen.findByText(T('ui.done.restart_generic'))
    expect(screen.getByText(T('ui.done.full_next', { folder: '/mine/folder-abc' }))).toBeTruthy()
  })
  it('with two folders, the one of this address wins whatever the order', async () => {
    await open([profile(), wd('/mine/folder-abc', BASE, 'w1'), wd('/other/folder-xyz', OTHER, 'w2')])
    await screen.findByText(T('ui.done.restart_generic'))
    expect(screen.getByText(T('ui.done.full_next', { folder: '/mine/folder-abc' }))).toBeTruthy()
    expect(screen.queryByText(T('ui.done.full_next', { folder: '/other/folder-xyz' }))).toBeNull()
    cleanup()
    await open([profile(), wd('/other/folder-xyz', OTHER, 'w2'), wd('/mine/folder-abc', BASE, 'w1')])
    await screen.findByText(T('ui.done.restart_generic'))
    expect(screen.getByText(T('ui.done.full_next', { folder: '/mine/folder-abc' }))).toBeTruthy()
  })
  it('guard: an older state file whose folder entry has no address still shows its folder', async () => {
    await open([profile(), wd('/old/folder-q', null)])
    await screen.findByText(T('ui.done.restart_generic'))
    expect(screen.getByText(T('ui.done.full_next', { folder: '/old/folder-q' }))).toBeTruthy()
  })
  it('a "tried it" note made on another Home Assistant does not mark this one as tried', async () => {
    await open([cfg('codex', BASE), tried('codex', OTHER)])
    await screen.findByText(T('ui.try.heading'))
    expect(document.querySelector('article.try-card[data-assistant="codex"]')).not.toBeNull()
    expect(document.body.textContent).not.toContain(T('ui.try.tried_line', { name: T('ui.assistant.codex.name'), date: 'November 22, 2026' }))
  })
  it('guard: a "tried it" note of this address still counts', async () => {
    await open([cfg('codex', BASE), cfg('claude_code', BASE), tried('claude_code', BASE)])
    await screen.findByText(T('ui.try.heading'))
    expect(cards()).toEqual(['codex'])
    expect(document.body.textContent).toContain(T('ui.try.tried_line', { name: T('ui.assistant.claude_code.name'), date: 'November 22, 2026' }))
  })
})

describe('audit LOW-05: an unreadable kit date', () => {
  const enc = { encrypted: true, kit_proven: true, automatic: true } as never
  it('does not throw and does not print "Invalid Date"', async () => {
    await open([cfg('codex', BASE)], { ...(enc as object), kit_proven_at: 'not a date' })
    await screen.findByText(T('ui.done.kit_checked', { date: '' }))
    expect(document.body.textContent).not.toMatch(/Invalid Date/)
    expect(screen.getByRole('button', { name: T('ui.done.finish') })).toBeTruthy()
  })
  it('guard: a valid date still shows', async () => {
    await open([cfg('codex', BASE)], { ...(enc as object), kit_proven_at: '2026-11-23T10:00:00Z' })
    expect(await screen.findByText(T('ui.done.kit_checked', { date: 'November 23, 2026' }))).toBeTruthy()
  })
})
