// Independent tests for audit HIGH-06: the "take back" panel on Connect.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Assistant, JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, makeAssistant, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const assistants: Assistant[] = [makeAssistant({ id: 'claude_code', installed: true, found: 'app' })]
const entry = (id: string, kind: string, over: Partial<JournalEntry> = {}): JournalEntry => ({
  id, time: '2026-11-22T10:00:00Z', kind, target: kind, text: 'test.engine.journal.token', params: { name: `e-${id}`, address: BASE }, undone: false, ...over,
})
const OTHER = 'http://other.test:8123'

async function open(journal: JournalEntry[], done = false) {
  const c = fakeClient(makeState('connect'))
  c.getAssistants.mockResolvedValue({ assistants })
  c.getJournal.mockResolvedValue({ entries: journal })
  if (done) c.getState.mockResolvedValue(makeState('connect', { steps: { ...makeState('connect').steps, connect: 'done' } }))
  await renderApp(c)
  return c
}
const listed = () => Array.from(document.querySelectorAll('.journal > li')).length
const undoClicks = async (button: string) => {
  fireEvent.click(await screen.findByRole('button', { name: button }))
  fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
}

describe('audit HIGH-06: Connect take back', () => {
  it('after a reload, an instructions entry of this address is listed and sent with the others', async () => {
    const c = await open([entry('t1', 'token'), entry('i1', 'instructions'), entry('k1', 'ssh_key')])
    await screen.findByText(T('ui.connect.earlier_heading'))
    await waitFor(() => expect(listed()).toBe(3))
    await undoClicks(T('ui.connect.earlier_button'))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(['t1', 'i1', 'k1']))
  })

  it('every kind the program makes and undoes for Connect is sent, none of the kept ones', async () => {
    const kinds = ['token', 'config_file', 'mcp_entry', 'mcp_scope', 'expose', 'ssh_key', 'ssh_app', 'profile', 'instructions']
    const kept = ['safety_backup', 'backup_copy', 'kit_proof', 'workdir', 'tried', 'helpers', 'workdir_deleted', 'backups']
    const c = await open([...kinds.map((k) => entry(`u-${k}`, k)), ...kept.map((k) => entry(`k-${k}`, k))])
    await screen.findByText(T('ui.connect.earlier_heading'))
    await undoClicks(T('ui.connect.earlier_button'))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(kinds.map((k) => `u-${k}`)))
  })

  it('guard: an entry of another Home Assistant, an undone entry and an address-less entry are never listed or sent', async () => {
    const c = await open([
      entry('a', 'token'),
      entry('x', 'token', { params: { name: 'e-x', address: OTHER } }),
      entry('y', 'ssh_key', { params: { name: 'e-y', address: OTHER } }),
      entry('u', 'config_file', { undone: true }),
      entry('n', 'config_file', { params: { name: 'e-n' } }),
    ])
    await screen.findByText(T('ui.connect.earlier_heading'))
    await screen.findByText(T('test.engine.journal.token', { name: 'e-a' }))
    expect(listed()).toBe(1)
    expect(screen.queryByText(T('test.engine.journal.token', { name: 'e-x' }))).toBeNull()
    await undoClicks(T('ui.connect.earlier_button'))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(['a']))
  })

  it('guard: entries of another address only: no panel', async () => {
    await open([entry('x', 'instructions', { params: { name: 'e-x', address: OTHER } })])
    await screen.findByRole('heading', { level: 1, name: T('step.connect.title') })
    expect(screen.queryByText(T('ui.connect.earlier_heading'))).toBeNull()
  })

  it('with the step done, an instructions entry of this address is listed; one of another address is not; no take back is offered', async () => {
    await open([entry('i1', 'instructions'), entry('t1', 'token'), entry('x', 'instructions', { params: { name: 'e-x', address: OTHER } })], true)
    await screen.findByText(T('ui.connect.already_done'))
    expect(await screen.findByText(T('test.engine.journal.token', { name: 'e-i1' }))).toBeTruthy()
    expect(screen.queryByText(T('test.engine.journal.token', { name: 'e-x' }))).toBeNull()
    expect(listed()).toBe(2)
    expect(screen.queryByRole('button', { name: T('ui.connect.earlier_button') })).toBeNull()
  })
})
