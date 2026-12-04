import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const entries: JournalEntry[] = [
  { id: 'j1', time: '2026-11-21T10:00:00Z', kind: 'token', target: 't', text: 'test.engine.journal.token', params: { name: 'tok-1' }, undone: false },
]

const cfg = (id: string, over: Partial<JournalEntry> = {}): JournalEntry => ({
  id: `c-${id}`, time: '2026-11-21T10:00:00Z', kind: 'config_file', target: `/x/${id}`, text: 'test.engine.journal.token',
  params: { assistant_id: id, assistant: id, name: id }, undone: false, ...over,
})

describe('Done', () => {
  it('guides each connected assistant, one card at a time, and nothing about the others', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [cfg('codex'), cfg('claude_code'), cfg('antigravity', { undone: true })] })
    await renderApp(c)
    openFolds()
    const guide = (await screen.findByRole('heading', { name: T('ui.try.heading') })).closest('section') as HTMLElement
    expect(guide.querySelector('li[data-assistant="antigravity"]')).toBeNull()
    expect(guide.querySelectorAll('article.try-card')).toHaveLength(1)
    const claude = guide.querySelector('article[data-assistant="claude_code"]') as HTMLElement
    expect(claude.textContent).toContain(T('ui.assistant.claude_code.restart'))
    expect(claude.textContent).toContain(T('ui.try.say.control'))
    expect(guide.querySelector('article[data-assistant="codex"]')).toBeNull()
    // not now: the next card is ChatGPT's, with its own exact way to quit
    fireEvent.click(within(claude).getByRole('button', { name: T('ui.try.skip') }))
    const codex = guide.querySelector('article[data-assistant="codex"]') as HTMLElement
    expect(codex.textContent).toContain(T('ui.assistant.codex.restart'))
    expect(T('ui.assistant.codex.restart')).toContain('Quit ChatGPT')
    expect(T('ui.assistant.codex.restart')).toContain('Log Out')
    expect(screen.queryByText(T('ui.done.restart_generic'))).toBeNull()
  })

  it('rows name files by their own name and keep the full place behind Details; the note that something was tried is kept, not undone', async () => {
    const c = fakeClient(makeState('done'))
    const tried: JournalEntry = { id: 't1', time: '2026-11-22T08:00:00Z', kind: 'tried', target: 'codex', text: 'test.engine.journal.token', params: { name: 'ChatGPT' }, undone: false }
    const file: JournalEntry = { id: 'f1', time: '2026-11-21T10:00:00Z', kind: 'config_file', target: '/home/u/.claude.json', text: 'test.engine.change.file', params: { assistant: 'Claude Code', assistant_id: 'claude_code', file: '/home/u/.claude.json' }, undone: false }
    c.getJournal.mockResolvedValue({ entries: [file, tried] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('test.engine.change.file', { assistant: 'Claude Code', file: '.claude.json' }))).toBeTruthy()
    const place = screen.getByText('/home/u/.claude.json')
    expect((place.closest('details') as HTMLDetailsElement).open).toBe(false)
    expect(within(place.closest('details') as HTMLElement).getByText(T('ui.common.details'))).toBeTruthy()
    expect(screen.getByText(T('ui.done.kept'))).toBeTruthy()
    // only the connection can be undone: the count is one
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_button') }))
    expect(screen.getByText(T('ui.done.undo_confirm.one', { n: 1 }))).toBeTruthy()
  })

  it('without a known assistant the restart line is generic', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.restart_generic'))).toBeTruthy()
  })

  it('says once that the assistant will ask first; the folder question only for Full helper', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE }))
    c.getJournal.mockResolvedValue({ entries })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.expect_asks'))).toBeTruthy()
    expect(screen.queryByText(T('ui.done.expect_trust'))).toBeNull()
    const full: JournalEntry = { id: 'p1', time: '2026-11-21T10:00:00Z', kind: 'profile', target: 'p', text: 'test.engine.journal.token', params: { address: BASE, name: 'p' }, undone: false }
    c.getJournal.mockResolvedValue({ entries: [...entries, full] })
    cleanup()
    const c2 = fakeClient(makeState('done', { base_url: BASE }))
    c2.getJournal.mockResolvedValue({ entries: [...entries, full] })
    await renderApp(c2)
    openFolds()
    expect(await screen.findByText(T('ui.done.expect_trust'))).toBeTruthy()
  })

  it('lists what changed behind "What changed", says what is in place, and offers the two idea pages', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [cfg('claude_code'), ...entries] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('test.engine.journal.token', { name: 'tok-1' }))).toBeTruthy()
    expect(screen.getByText(T('ui.done.inplace.assistants', { names: 'Claude' }))).toBeTruthy()
    expect(screen.getByText(T('ui.done.inplace.level', { level: T('ui.try.level.control') }))).toBeTruthy()
    expect(screen.getByRole('button', { name: T('ui.guide.done_button') })).toBeTruthy()
    expect(screen.getByRole('button', { name: T('ui.guide.done_boards_button') })).toBeTruthy()
    // the example sentences are not on this page any more: they live on First prompts
    expect(screen.queryByText(T('ui.done.control.1'))).toBeNull()
    expect(screen.getByText(T('ui.done.undo_does_not'))).toBeTruthy()
  })

  it('what is in place says Automatic backups only when Home Assistant reports them', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [cfg('claude_code'), ...entries] })
    c.getBackups.mockResolvedValue({ automatic: true, existing: true, agents: [], emergency_kit_needed: false, locations: [] })
    await renderApp(c)
    expect(await screen.findByText(T('ui.done.inplace.backups_on'))).toBeTruthy()
  })

  it('undo asks first, then undoes everything', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries })
    c.undo.mockResolvedValue({ results: [{ id: 'j1', ok: true }] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    expect(c.undo).not.toHaveBeenCalled()
    expect(screen.getByText(T('ui.done.undo_confirm.one', { n: 1 }))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith([]))
    expect(await screen.findByText(T('ui.done.undo_all_ok'))).toBeTruthy()
  })

  it('finishing stops the program and says so', async () => {
    const c = fakeClient(makeState('done'))
    await renderApp(c)
    openFolds()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.finish') }))
    await waitFor(() => expect(c.quit).toHaveBeenCalled())
    expect((await screen.findByRole('heading', { level: 1 })).textContent).toBe(T('ui.stopped.heading'))
  })

  it('shows an undo error', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries })
    c.undo.mockRejectedValue(new ApiError(500, 'test.engine.error.unreachable'))
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
  })

  it('the safety backup is kept, not counted for undo; the undo button goes once nothing is left', async () => {
    const c = fakeClient(makeState('done'))
    const safety: JournalEntry = { id: 's1', time: '2026-11-21T09:00:00Z', kind: 'safety_backup', target: 'b', text: 'test.engine.journal.token', params: { name: 'backup' }, undone: false }
    c.getJournal.mockResolvedValueOnce({ entries: [safety, ...entries] }).mockResolvedValue({ entries: [safety, { ...entries[0], undone: true }] })
    c.undo.mockResolvedValue({ results: [{ id: 'j1', ok: true }] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.kept'))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_button') }))
    expect(screen.getByText(T('ui.done.undo_confirm.one', { n: 1 }))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading_undone') })).toBeTruthy()
    expect(screen.queryByRole('button', { name: T('ui.done.undo_button') })).toBeNull()
  })

  it('the copy of the safety backup on this computer is kept too: not counted for undo', async () => {
    const c = fakeClient(makeState('done'))
    const copy: JournalEntry = { id: 'c1', time: '2026-11-21T09:05:00Z', kind: 'backup_copy', target: 'b', text: 'test.engine.journal.token', params: { name: 'copy' }, undone: false }
    c.getJournal.mockResolvedValue({ entries: [copy] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.kept'))).toBeTruthy()
    expect(screen.queryByRole('button', { name: T('ui.done.undo_button') })).toBeNull()
  })

  describe('the emergency kit on the last page', () => {
    const enc = { automatic: true, existing: true, agents: [], emergency_kit_needed: false, encrypted: true }

    it('encrypted and never proven: a warning at the top with the link and the proof', async () => {
      const c = fakeClient(makeState('done'))
      c.getBackups.mockResolvedValue(enc)
      await renderApp(c)
      openFolds()
      const heading = await screen.findByRole('heading', { name: T('ui.kitwarn.heading') })
      expect(heading.closest('section')!.compareDocumentPosition(screen.getByRole('heading', { level: 2, name: T('ui.done.restart_heading') })) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      expect(screen.getByLabelText(T('ui.backups.kit_last4_label'))).toBeTruthy()
      expect(screen.queryByText(T('ui.done.kit_waived'))).toBeNull()
    })

    it('went on without proving: the same warning with a line that says so', async () => {
      const c = fakeClient(makeState('done'))
      c.getBackups.mockResolvedValue({ ...enc, kit_waived: true })
      await renderApp(c)
      openFolds()
      expect(await screen.findByText(T('ui.done.kit_waived'))).toBeTruthy()
      expect(screen.getByRole('heading', { name: T('ui.kitwarn.heading') })).toBeTruthy()
    })

    it('proving it there replaces the warning with the quiet line', async () => {
      const c = fakeClient(makeState('done'))
      c.getBackups.mockResolvedValueOnce(enc).mockResolvedValue({ ...enc, kit_proven: true, kit_proven_at: '2026-11-23T10:00:00Z' })
      await renderApp(c)
      openFolds()
      fireEvent.change(await screen.findByLabelText(T('ui.backups.kit_last4_label')), { target: { value: '2345' } })
      fireEvent.click(screen.getByRole('button', { name: T('ui.backups.kit_last4_button') }))
      expect(await screen.findByText(T('ui.done.kit_checked', { date: 'November 23, 2026' }))).toBeTruthy()
      expect(screen.queryByText(T('ui.kitwarn.heading'))).toBeNull()
    })

    it('a date that cannot be read does not break the page', async () => {
      const c = fakeClient(makeState('done'))
      c.getBackups.mockResolvedValue({ ...enc, kit_proven: true, kit_proven_at: 'not a date' })
      await renderApp(c)
      openFolds()
      expect(await screen.findByText(T('ui.done.kit_checked', { date: '' }))).toBeTruthy()
    })

    it('proven: only the quiet line with the date; not encrypted: nothing', async () => {
      const c = fakeClient(makeState('done'))
      c.getBackups.mockResolvedValue({ ...enc, kit_proven: true, kit_proven_at: '2026-11-23T10:00:00Z' })
      const { unmount } = await renderApp(c)
      openFolds()
      expect(await screen.findByText(T('ui.done.kit_checked', { date: 'November 23, 2026' }))).toBeTruthy()
      expect(screen.queryByText(T('ui.kitwarn.heading'))).toBeNull()
      unmount()
      const c2 = fakeClient(makeState('done'))
      c2.getBackups.mockResolvedValue({ ...enc, encrypted: false })
      await renderApp(c2)
      openFolds()
      await screen.findByText(T('ui.done.changed_heading'))
      expect(screen.queryByText(T('ui.kitwarn.heading'))).toBeNull()
      expect(screen.queryByText(/Emergency kit: checked/)).toBeNull()
    })
  })

  it('entries left alone on purpose are notes, not failures', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries })
    c.undo.mockResolvedValue({ results: [{ id: 'j1', ok: false, error: 'engine.undo_skipped_changed' }] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    expect(await screen.findByText(T('ui.done.undo_some_kept'))).toBeTruthy()
    expect(document.querySelector('.journal .is-note')).toBeTruthy()
    expect(document.querySelector('.journal .is-failed')).toBeNull()
  })

  it('a quit that loses the connection because the program stopped counts as finished', async () => {
    const c = fakeClient(makeState('done'))
    c.quit.mockRejectedValue(new ApiError(0, 'error.network'))
    await renderApp(c)
    openFolds()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.finish') }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.stopped.heading') })).toBeTruthy()
  })

  it('after a partial undo: one list, each entry once, the one not undone says why', async () => {
    const c = fakeClient(makeState('done'))
    const two: JournalEntry[] = [...entries, { ...entries[0], id: 'j2', params: { name: 'tok-2' } }]
    c.getJournal.mockResolvedValueOnce({ entries: two }).mockResolvedValue({ entries: [{ ...two[0], undone: true }, two[1]] })
    c.undo.mockResolvedValue({ results: [{ id: 'j1', ok: true }, { id: 'j2', ok: false, error: 'test.engine.error.write' }] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    expect(await screen.findByText(T('test.engine.error.write'))).toBeTruthy()
    // Each entry appears once, with its state.
    expect(screen.getAllByText(T('test.engine.journal.token', { name: 'tok-1' }))).toHaveLength(1)
    expect(screen.getAllByText(T('test.engine.journal.token', { name: 'tok-2' }))).toHaveLength(1)
    expect(screen.getByText(T('ui.done.not_undone'))).toBeTruthy()
  })

  it('after an undo and a new apply: what is in place comes first, the undone rows are folded below, closed, with their count', async () => {
    const old = (id: string): JournalEntry => ({ ...entries[0], id, params: { name: `old-${id}` }, undone: true })
    const c = fakeClient(makeState('done'), {
      getJournal: async () => ({ entries: [old('o1'), old('o2'), { ...entries[0], id: 'n1', params: { name: 'new-1' } }] }),
    })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('test.engine.journal.token', { name: 'new-1' }))).toBeTruthy()
    const folded = document.querySelector('details.journal-undone') as HTMLDetailsElement
    expect(folded).toBeTruthy()
    expect(folded.open).toBe(false)
    expect(within(folded).getByText(T('ui.done.undone_earlier.other', { count: 2 }))).toBeTruthy()
    expect(within(folded).getAllByText(T('ui.done.undone'))).toHaveLength(2)
    // the new row is outside the fold and before it
    const fresh = screen.getByText(T('test.engine.journal.token', { name: 'new-1' }))
    expect(folded.contains(fresh)).toBe(false)
    expect(fresh.compareDocumentPosition(folded) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    // no undone row among the ones in place
    expect(document.querySelectorAll('.journal .is-undone')).toHaveLength(2)
    expect(document.querySelectorAll('ol.journal:not(details *) .is-undone')).toHaveLength(0)
  })

  it('with only undone rows there is no empty list above the fold; one undone row says change, not changes', async () => {
    const c = fakeClient(makeState('done'), { getJournal: async () => ({ entries: [{ ...entries[0], undone: true }] }) })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.undone_earlier.one', { count: 1 }))).toBeTruthy()
    expect(document.querySelectorAll('ol.journal:not(details *)')).toHaveLength(0)
  })

  it('after a full undo: every entry reads Undone, links and Back are hidden, the finish text is the undone one', async () => {
    const c = fakeClient(makeState('done'))
    const two: JournalEntry[] = [...entries, { ...entries[0], id: 'j2', params: { name: 'tok-2' } }]
    c.getJournal.mockResolvedValueOnce({ entries: two }).mockResolvedValue({ entries: two.map((e) => ({ ...e, undone: true })) })
    c.undo.mockResolvedValue({ results: [{ id: 'j1', ok: true }, { id: 'j2', ok: true }] })
    await renderApp(c)
    openFolds()
    expect(screen.getByRole('button', { name: T('ui.common.back') })).toBeTruthy()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading_undone') })).toBeTruthy()
    expect(screen.getAllByText(T('ui.done.undone'))).toHaveLength(2)
    expect(screen.getByText(T('ui.done.finish_body_undone'))).toBeTruthy()
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.done.integrations_link')) })).toBeNull()
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.done.tokens_link')) })).toBeNull()
    expect(screen.queryByRole('button', { name: T('ui.common.back') })).toBeNull()
  })

  it('an expose entry in the undo result keeps its fold-out, closed', async () => {
    const c = fakeClient(makeState('done'))
    const ex: JournalEntry = { id: 'e1', time: '2026-11-21T10:00:00Z', kind: 'expose', target: 'x', text: 'test.engine.change.expose', params: { count: '2', names: 'Lamp\nLock' }, undone: false }
    c.getJournal.mockResolvedValueOnce({ entries: [ex] }).mockResolvedValue({ entries: [{ ...ex, undone: true }] })
    c.undo.mockResolvedValue({ results: [{ id: 'e1', ok: true }] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    await screen.findByText(T('ui.done.undo_all_ok'))
    const fold = screen.getByText(T('ui.plan.show_names', { count: '2' }))
    const details = fold.closest('details') as HTMLDetailsElement
    expect(details.open).toBe(false)
    expect(details.closest('li')?.className).toContain('is-undone')
  })

  it('after everything is undone the page stops talking about a connection', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [{ ...entries[0], undone: true }] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading_undone') })).toBeTruthy()
    expect(screen.getByText(T('ui.done.finish_body_undone'))).toBeTruthy()
    expect(screen.queryByText(T('ui.done.finish_body'))).toBeNull()
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.done.integrations_link')) })).toBeNull()
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.done.tokens_link')) })).toBeNull()
    expect(screen.queryByRole('button', { name: T('ui.common.back') })).toBeNull()
  })

  it('expose entries fold out their names in the journal, closed', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [{ id: 'e1', time: '2026-11-21T10:00:00Z', kind: 'expose', target: 'x', text: 'test.engine.change.expose', params: { count: '2', names: 'Lamp\nLock' }, undone: false }] })
    await renderApp(c)
    openFolds()
    const fold = await screen.findByText(T('ui.plan.show_names', { count: '2' }))
    expect((fold.closest('details') as HTMLDetailsElement).open).toBe(false)
  })

  it('after sharing devices no list item is blank, even when a name is empty or only spaces', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [{ id: 'e1', time: '2026-11-21T10:00:00Z', kind: 'expose', target: 'x', text: 'test.engine.change.expose', params: { count: '4', names: 'Lamp\n \n\nLock' }, undone: false }] })
    await renderApp(c)
    openFolds()
    await screen.findByText(T('ui.plan.show_names', { count: '4' }))
    const items = [...document.querySelectorAll('ol.journal li, details.names li')]
    expect(items.length).toBeGreaterThan(1)
    for (const li of items) expect((li.textContent ?? '').trim()).not.toBe('')
    expect(document.querySelectorAll('details.names li').length).toBe(2)
  })

  it('an undo note is shown under its entry, with its placeholders filled', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({
      entries: [{ ...entries[0], undone: true, params: { name: 'tok-1', previous_file: '/home/u/.claude.json.2026-11-21', undo_note: 'test.engine.note.previous' } }],
    })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('test.engine.note.previous', { previous_file: '.claude.json.2026-11-21' }))).toBeTruthy()
  })

  it('an undo reason gets the entry params, so no {placeholder} is left', async () => {
    const c = fakeClient(makeState('done'))
    const e: JournalEntry = { ...entries[0], params: { name: 'tok-1', address: 'http://other.test:8123' } }
    // one entry of the connected Home Assistant keeps "Undo everything" offered; the other address's entry is left alone
    const mine: JournalEntry = { ...entries[0], id: 'j-mine', params: { name: 'tok-2', address: BASE } }
    c.getJournal.mockResolvedValue({ entries: [e, mine] })
    c.undo.mockResolvedValue({ results: [{ id: 'j1', ok: false, error: 'test.engine.undo.other_host' }] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    expect(await screen.findByText(T('test.engine.undo.other_host', { address: 'http://other.test:8123' }))).toBeTruthy()
  })

  it('the undo confirmation counts with plural forms', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [...entries, { ...entries[0], id: 'j2' }] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.done.undo_button') }))
    expect(screen.getByText(T('ui.done.undo_confirm.other', { n: 2 }))).toBeTruthy()
  })

  const live = (kind: string, address = BASE, undone = false): JournalEntry => ({ id: `l-${kind}-${address}`, time: '2026-11-22T10:00:01Z', kind, target: 't', text: 'test.engine.journal.token', params: { address, name: 'x' }, undone })

  const workdir: JournalEntry = { id: 'w1', time: '2026-11-22T10:00:00Z', kind: 'workdir', target: '~/ha-config', text: 'test.engine.journal.workdir', params: { folder: '~/ha-config' }, undone: false }

  it('a working folder is kept, not counted for undo, and the page says where it is and what to do next', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [workdir, live('profile'), ...entries] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.full_next', { folder: '~/ha-config' }))).toBeTruthy()
    expect(screen.getByText(T('ui.done.kept'))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_button') }))
    expect(screen.getByText(T('ui.done.undo_confirm.other', { n: 2 }))).toBeTruthy()
  })

  it('without a working folder the next-step paragraph is not shown', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries })
    await renderApp(c)
    openFolds()
    await screen.findByText(T('test.engine.journal.token', { name: 'tok-1' }))
    expect(screen.queryByText(/start it there/)).toBeNull()
  })

  it('a working folder entry without a folder gets the generic next-step sentence', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [{ ...workdir, text: 'test.engine.journal.token', params: { name: 'folder-less' } }, live('ssh_key'), ...entries] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.full_next_nofolder'))).toBeTruthy()
  })

  it('Full undone and Control applied afterwards: the Control list, though the working folder stays', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [workdir, live('ssh_key', BASE, true), live('profile', BASE, true), cfg('claude_code'), ...entries] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.inplace.level', { level: T('ui.try.level.control') }))).toBeTruthy()
    expect(screen.queryByText(T('ui.done.full_next', { folder: '~/ha-config' }))).toBeNull()
  })

  it('Full for another Home Assistant does not make the Full list', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [workdir, live('ssh_key', 'http://other.test:8123'), live('profile', 'http://other.test:8123'), cfg('claude_code'), ...entries] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.inplace.level', { level: T('ui.try.level.control') }))).toBeTruthy()
    expect(screen.queryByText(T('ui.done.inplace.level', { level: T('ui.try.level.full') }))).toBeNull()
  })

  const OTHER = 'http://other.test:8123'
  const at = (e: JournalEntry, address: string): JournalEntry => ({ ...e, params: { ...e.params, address } })

  it('an assistant connected to another Home Assistant, and its working folder, are not claimed for this one', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [at(cfg('claude_code'), OTHER), at(cfg('codex'), BASE), ...entries] })
    await renderApp(c)
    openFolds()
    const guide = (await screen.findByRole('heading', { name: T('ui.try.heading') })).closest('section') as HTMLElement
    expect(guide.querySelector('article[data-assistant="codex"]')).toBeTruthy()
    expect(guide.querySelector('article[data-assistant="claude_code"]')).toBeNull()
  })

  it('the working folder of another Home Assistant is not shown as this one\'s', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [at(workdir, OTHER), live('profile'), ...entries] })
    await renderApp(c)
    openFolds()
    expect(await screen.findByText(T('ui.done.full_next_nofolder'))).toBeTruthy()
    expect(screen.queryByText(T('ui.done.full_next', { folder: '~/ha-config' }))).toBeNull()
  })

  it('entries from older state files without an address still count, so a finished set-up does not disappear', async () => {
    const c = fakeClient(makeState('done'))
    c.getJournal.mockResolvedValue({ entries: [workdir, cfg('claude_code'), live('profile')] })
    await renderApp(c)
    openFolds()
    const guide = (await screen.findByRole('heading', { name: T('ui.try.heading') })).closest('section') as HTMLElement
    expect(guide.querySelector('article[data-assistant="claude_code"]')).toBeTruthy()
  })
})
