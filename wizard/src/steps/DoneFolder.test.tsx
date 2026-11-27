// The working folder after Undo: shown in plain words, with "Show me the folder" and "Delete the folder".
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const FOLDER = 'C:\\Users\\Anne\\ha-config'
const at = '2026-11-21T10:00:00Z'
const workdir = (over: Partial<JournalEntry> = {}): JournalEntry => ({ id: 'w1', time: at, kind: 'workdir', target: FOLDER, text: 'test.engine.journal.token', params: { folder: FOLDER, address: BASE, name: 'w' }, undone: false, ...over })
const profile = (over: Partial<JournalEntry> = {}): JournalEntry => ({ id: 'p1', time: at, kind: 'profile', target: 'p', text: 'test.engine.journal.token', params: { address: BASE, name: 'p' }, undone: false, ...over })
const config: JournalEntry = { id: 'c1', time: at, kind: 'config_file', target: '/x', text: 'test.engine.journal.token', params: { assistant_id: 'codex', name: 'c' }, undone: false }

afterEach(() => cleanup())

async function open(entries: JournalEntry[]) {
  const c = fakeClient(makeState('done', { base_url: BASE }))
  c.getJournal.mockResolvedValue({ entries })
  await renderApp(c)
  openFolds()
  await screen.findByRole('button', { name: T('ui.done.finish') })
  await waitFor(() => expect(c.getJournal).toHaveBeenCalled())
  return c
}
const section = () => (screen.queryByRole('heading', { name: T('ui.done.folder_heading') })?.closest('section') ?? null) as HTMLElement | null

describe('Done: what Undo leaves is said where Undo is offered', () => {
  it('says in view that the copy with the passwords file stays, when there is a copy; says nothing of it when there is none', async () => {
    await open([config, profile(), workdir()])
    const stays = await screen.findByText(T('ui.done.undo_stays'))
    expect(stays.closest('details')).toBeNull()
    expect(stays.closest('section')?.contains(screen.getByRole('button', { name: T('ui.done.undo_button') }))).toBe(true)
    cleanup()
    await open([config])
    expect(screen.queryByText(T('ui.done.undo_stays'))).toBeNull()
  })

  it('after an Undo it says where to click to connect again: the step by name, and where the list is on a narrow window', async () => {
    await open([{ ...config, undone: true }])
    const lead = await screen.findByText(T('ui.done.lead_undone', { step: T('step.access.title') }))
    expect(lead.textContent).toContain('"Choose access level"')
    expect(lead.textContent).toContain('narrow window')
  })

  it('no longer holds the fold that told the person to run the program again for Full helper', async () => {
    await open([config])
    expect(screen.queryByText(/Run this program again and choose Full helper/)).toBeNull()
    expect(screen.queryByText(/Details: more access/)).toBeNull()
  })
})

describe('Done: the working folder Undo leaves', () => {
  it('is not offered while the Full helper is still in place', async () => {
    await open([config, profile(), workdir()])
    await screen.findByText(T('test.engine.journal.token', { name: 'w' }))
    expect(section()).toBeNull()
  })

  it('after an Undo it says what the folder holds, in plain words, with its place', async () => {
    await open([config, profile({ undone: true }), workdir()])
    const s = await waitFor(() => {
      const x = section()
      if (!x) throw new Error('no section')
      return x
    })
    expect(s.textContent).toContain(T('ui.done.folder_left', { folder: FOLDER }))
    expect(T('ui.done.folder_left', { folder: FOLDER })).toContain('including its passwords file')
    expect(within(s).getByRole('button', { name: T('ui.try.show_folder') })).toBeTruthy()
    expect(within(s).getByRole('button', { name: T('ui.done.folder_delete') })).toBeTruthy()
  })

  it('"Show me the folder" opens it with a call that carries nothing', async () => {
    const c = await open([workdir()])
    const s = await waitFor(() => section() as HTMLElement)
    fireEvent.click(within(s).getByRole('button', { name: T('ui.try.show_folder') }))
    await waitFor(() => expect(c.openFolder).toHaveBeenCalledWith())
  })

  it('"Delete the folder" asks once more, naming the folder and saying it cannot be taken back; cancel deletes nothing', async () => {
    const c = await open([workdir()])
    const s = await waitFor(() => section() as HTMLElement)
    fireEvent.click(within(s).getByRole('button', { name: T('ui.done.folder_delete') }))
    expect(c.deleteFolder).not.toHaveBeenCalled()
    const q = T('ui.done.folder_confirm', { folder: FOLDER })
    expect(within(s).getByText(q)).toBeTruthy()
    expect(q).toContain(FOLDER)
    expect(q).toContain('cannot be taken back')
    fireEvent.click(within(s).getByRole('button', { name: T('ui.common.cancel') }))
    expect(c.deleteFolder).not.toHaveBeenCalled()
    expect(within(s).getByRole('button', { name: T('ui.done.folder_delete') })).toBeTruthy()
  })

  it('yes deletes it, the journal is read again and the page says it is gone', async () => {
    const c = await open([workdir()])
    c.getJournal.mockResolvedValue({ entries: [workdir({ undone: true })] })
    const s = await waitFor(() => section() as HTMLElement)
    fireEvent.click(within(s).getByRole('button', { name: T('ui.done.folder_delete') }))
    fireEvent.click(within(s).getByRole('button', { name: T('ui.done.folder_yes') }))
    await waitFor(() => expect(c.deleteFolder).toHaveBeenCalledWith())
    expect(await screen.findByText(T('ui.done.folder_deleted', { folder: FOLDER }))).toBeTruthy()
    expect(section()).toBeNull()
  })

  it('when the engine refuses (something has the folder open) the words are shown and the folder stays', async () => {
    const c = await open([workdir()])
    c.deleteFolder.mockRejectedValue(new ApiError(409, 'test.engine.error.unreachable'))
    const s = await waitFor(() => section() as HTMLElement)
    fireEvent.click(within(s).getByRole('button', { name: T('ui.done.folder_delete') }))
    fireEvent.click(within(s).getByRole('button', { name: T('ui.done.folder_yes') }))
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
    expect(section()).toBeTruthy()
  })

  it('the helper scripts have their row, kept like the folder (not counted for undo)', async () => {
    const helpers: JournalEntry = { id: 'h1', time: at, kind: 'helpers', target: FOLDER, text: 'test.engine.journal.token', params: { folder: FOLDER, name: 'helpers-row' }, undone: false }
    await open([config, profile(), workdir(), helpers])
    expect(await screen.findByText(T('test.engine.journal.token', { name: 'helpers-row' }))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_button') }))
    expect(screen.getByText(T('ui.done.undo_confirm.other', { n: 2 }))).toBeTruthy() // config and profile only
  })
})

describe('Done: rows that follow the folder', () => {
  it('say "Deleted with the folder", not "Kept", once the folder is deleted; the deletion record is a change, and an earlier one is history', async () => {
    const note = (n: string) => ({ undo_note: n, folder: FOLDER })
    const rows: JournalEntry[] = [
      { id: 'w1', time: at, kind: 'workdir', target: FOLDER, text: 'test.engine.journal.token', params: { ...note('test.engine.note.own'), name: 'folder-row', skipped: 'x' }, undone: true },
      { id: 'h1', time: at, kind: 'helpers', target: FOLDER, text: 'test.engine.journal.token', params: { ...note('engine.note.deleted_with_folder'), name: 'helpers-row' }, undone: true },
      { id: 'd1', time: at, kind: 'workdir_deleted', target: FOLDER, text: 'test.engine.journal.token', params: { name: 'deleted-row', folder: FOLDER }, undone: false },
      { id: 'd0', time: at, kind: 'workdir_deleted', target: FOLDER, text: 'test.engine.journal.token', params: { ...note('engine.note.folder_again'), name: 'old-deleted-row' }, undone: true },
    ]
    await open(rows)
    const current = await screen.findByText(T('test.engine.journal.token', { name: 'deleted-row' }))
    expect(current.closest('li')?.textContent).not.toContain(T('ui.done.kept'))
    // the rows that went with the folder, and the earlier record, sit under "Undone earlier" with their own words
    const fold = document.querySelector('details.journal-undone') as HTMLElement
    expect(fold).toBeTruthy()
    const helpers = within(fold).getByText(T('test.engine.journal.token', { name: 'helpers-row' })).closest('li') as HTMLElement
    expect(helpers.textContent).toContain(T('ui.done.deleted'))
    expect(helpers.textContent).not.toContain(T('ui.done.kept'))
    const older = within(fold).getByText(T('test.engine.journal.token', { name: 'old-deleted-row' })).closest('li') as HTMLElement
    expect(older.textContent).toContain(T('ui.done.replaced_later'))
    // the current list does not hold them
    expect(document.querySelector('ol.journal')?.textContent).not.toContain('helpers-row')
  })
})
