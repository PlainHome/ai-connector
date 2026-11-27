import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { IDEA_GROUPS, type JournalEntry } from '../api/types.ts'
import { setupFinished } from '../context.ts'
import { BASE, FACTS_OS, fakeClient, IDEAS, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const full: JournalEntry = { id: 'p1', time: '2026-11-21T10:00:00Z', kind: 'profile', target: 'p', text: 'test.engine.journal.token', params: { address: BASE, name: 'p' }, undone: false }

/** A finished set-up that the program was opened again on: the engine is back at Sign in. */
const finishedState = (over = {}) => {
  const s = makeState('signin', { base_url: BASE, signed_in: false })
  return { ...s, steps: { ...s.steps, find: 'done', signin: 'todo', check: 'todo', backup: 'done', assistants: 'done', access: 'done', connect: 'done', backups: 'done', done: 'todo' }, ...over } as ReturnType<typeof makeState>
}

/** Opens every group and every line, so what is inside them can be looked at. */
function expandAll() {
  for (const b of document.querySelectorAll<HTMLButtonElement>('button.fold-btn[aria-expanded="false"]')) fireEvent.click(b)
  for (const b of document.querySelectorAll<HTMLButtonElement>('button.idea-toggle[aria-expanded="false"]')) fireEvent.click(b)
}

describe('the First prompts page', () => {
  it('opens from the Done page; shows the groups as chips and folds, the first open, every idea with Copy', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })).toBeTruthy()
    expect(screen.getByText(T('ui.guide.prompts_lead'))).toBeTruthy()
    const per = (g: string) => IDEAS.filter((i) => i.group === g).length
    expect([per('know'), per('dashboard'), per('automations'), per('car'), per('local')]).toEqual([3, 3, 4, 2, 3])
    const chips = within(screen.getByRole('navigation', { name: T('ui.guide.groups_label') }))
    for (const g of IDEA_GROUPS) expect(chips.getByRole('button', { name: new RegExp(`${T(`ui.guide.group.${g}`)}\\s*${per(g)}`) })).toBeTruthy()
    // one fold per group, in the catalogue's group order; only the first is open
    const folds = Array.from(document.querySelectorAll<HTMLButtonElement>('button.fold-btn'))
    expect(folds.map((b) => b.getAttribute('aria-expanded'))).toEqual(['true', 'false', 'false', 'false', 'false'])
    expect(folds.map((b) => b.querySelector('.fold-title')?.textContent)).toEqual(IDEA_GROUPS.map((g) => T(`ui.guide.group.${g}`)))
    expect(IDEA_GROUPS.slice()).toEqual(['know', 'dashboard', 'automations', 'car', 'local'])
    // a chip opens its group
    fireEvent.click(chips.getByRole('button', { name: new RegExp(T('ui.guide.group.local')) }))
    for (const i of IDEAS.filter((x) => x.group === 'know' || x.group === 'local')) {
      const item = screen.getByText(T(i.text)).closest('li') as HTMLElement
      expect(within(item).getByRole('button', { name: T('ui.guide.copy_for', { idea: T(i.text) }) })).toBeTruthy()
      // what it needs shows only after the line is opened
      expect(within(item).queryByText(T(i.needs))).toBeNull()
    }
    expect(c.trail).toHaveBeenCalledWith('guide')
  })

  it('every idea of the catalogue is on the page, each under its own group, groups in catalogue order', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    expandAll()
    const lines = Array.from(document.querySelectorAll<HTMLElement>('li.idea-line'))
    expect(lines.map((l) => l.querySelector('.idea-sentence')?.textContent)).toEqual(
      IDEA_GROUPS.flatMap((g) => IDEAS.filter((i) => i.group === g).map((i) => T(i.text))),
    )
    for (const g of IDEA_GROUPS) {
      const grp = document.getElementById(`grp-${g}`) as HTMLElement
      expect(Array.from(grp.querySelectorAll('.idea-sentence')).map((e) => e.textContent)).toEqual(IDEAS.filter((i) => i.group === g).map((i) => T(i.text)))
    }
    // the catalogue's own group order is the page's group order
    const seen = [...new Set(IDEAS.map((i) => i.group))]
    expect(seen).toEqual(IDEA_GROUPS.filter((g) => seen.includes(g)))
  })

  it('the advice to read what the assistant wants to do sits right under the introduction, in normal text', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    const how = await screen.findByText(T('ui.guide.how'))
    expect(how.classList.contains('field-hint')).toBe(false)
    const lead = screen.getByText(T('ui.guide.prompts_lead')).closest('.lead') as HTMLElement
    expect(lead.nextElementSibling).toBe(how)
  })

  it('only the idea copied last shows its confirmation, in a live region that is always in the page', async () => {
    Object.assign(navigator, { clipboard: { writeText: vi.fn(async () => undefined) } })
    const c = fakeClient(makeState('done', { base_url: BASE }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.copy_for', { idea: T(IDEAS[0].text) }) }))
    expect(await screen.findAllByText(T('ui.guide.copied'))).toHaveLength(1)
    fireEvent.click(screen.getByRole('button', { name: T('ui.guide.copy_for', { idea: T(IDEAS[1].text) }) }))
    await waitFor(() => expect(screen.getAllByText(T('ui.guide.copied'))).toHaveLength(1))
    const regions = document.querySelectorAll('li.idea-line [role="status"][aria-live="polite"]')
    expect(regions.length).toBeGreaterThan(1)
  })

  it('a line opens on click and shows what it will probably need; a keyboard user can open it and reach Copy', async () => {
    const write = vi.fn(async () => undefined)
    Object.assign(navigator, { clipboard: { writeText: write } })
    const c = fakeClient(makeState('done', { base_url: BASE }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    const idea = IDEAS[0]
    const li = (await screen.findByText(T(idea.text))).closest('li') as HTMLElement
    const toggle = li.querySelector('button.idea-toggle') as HTMLButtonElement
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
    // a button is focusable and Enter/Space on it is a click: the line opens, and Copy is the next stop
    toggle.focus()
    expect(document.activeElement).toBe(toggle)
    fireEvent.click(toggle)
    expect(toggle.getAttribute('aria-expanded')).toBe('true')
    expect(within(li).getByText(T('ui.guide.needs_label'))).toBeTruthy()
    expect(within(li).getByText(T(idea.needs), { exact: false })).toBeTruthy()
    const copy = within(li).getByRole('button', { name: T('ui.guide.copy_for', { idea: T(idea.text) }) })
    expect(copy.tabIndex).toBe(0)
    expect(toggle.compareDocumentPosition(copy) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    fireEvent.click(copy)
    await waitFor(() => expect(write).toHaveBeenCalledWith(T(idea.text)))
    fireEvent.click(toggle)
    expect(toggle.getAttribute('aria-expanded')).toBe('false')
  })

  it('Copy works without opening the line, and ideas that need Full helper carry the tag at all times', async () => {
    const write = vi.fn(async () => undefined)
    Object.assign(navigator, { clipboard: { writeText: write } })
    const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    const full = IDEAS.find((i) => i.needs_full && i.group === 'know')!
    const easy = IDEAS.find((i) => !i.needs_full && i.group === 'know')!
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.copy_for', { idea: T(full.text) }) }))
    await waitFor(() => expect(write).toHaveBeenCalledWith(T(full.text)))
    const tagIn = (i: typeof full) => within(screen.getByText(T(i.text)).closest('li') as HTMLElement).queryAllByText(T('ui.guide.needs_full')).length
    expect(tagIn(full)).toBe(1)
    expect(tagIn(easy)).toBe(0)
    // the tag is not hidden inside the closed part
    expect((screen.getByText(T(full.text)).closest('li') as HTMLElement).querySelector('.idea-more')).toBeNull()
  })

  it('copies the sentence; without a clipboard it selects the sentence and says so', async () => {
    const write = vi.fn(async () => undefined)
    Object.assign(navigator, { clipboard: { writeText: write } })
    const c = fakeClient(makeState('done', { base_url: BASE }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    const idea = IDEAS[0]
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.copy_for', { idea: T(idea.text) }) }))
    await waitFor(() => expect(write).toHaveBeenCalledWith(T(idea.text)))
    expect(await screen.findByText(T('ui.guide.copied'))).toBeTruthy()
    Object.assign(navigator, { clipboard: { writeText: async () => Promise.reject(new Error('no')) } })
    fireEvent.click(screen.getByRole('button', { name: T('ui.guide.copy_for', { idea: T(IDEAS[1].text) }) }))
    expect(await screen.findByText(T('ui.guide.press_copy'))).toBeTruthy()
  })

  it('with Control only, ideas that need Full helper say so and offer the way up; with Full they do not', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true, can_visit: ['access'] }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    const needing = IDEAS.filter((i) => i.needs_full).length
    await waitFor(() => expect(screen.getAllByText(T('ui.guide.needs_full'))).toHaveLength(IDEAS.filter((i) => i.needs_full && i.group === 'know').length))
    expandAll()
    expect(screen.getAllByText(T('ui.guide.needs_full'))).toHaveLength(needing)
    expect(screen.getAllByRole('button', { name: T('ui.guide.moveup') })).toHaveLength(needing)
    // an idea that Control can do carries no such note
    const easy = IDEAS.find((i) => !i.needs_full)!
    expect(within(screen.getByText(T(easy.text)).closest('li') as HTMLElement).queryByText(T('ui.guide.needs_full'))).toBeNull()

    const c2 = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true, can_visit: ['access'] }))
    c2.getJournal.mockResolvedValue({ entries: [full] })
    document.body.innerHTML = ''
    await renderApp(c2)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    await waitFor(() => expect(c2.getJournal).toHaveBeenCalled())
    expandAll()
    expect(screen.getAllByText(T('ui.guide.needs_full')).length).toBeGreaterThan(0) // the tag stays: it says what the idea needs
    expect(screen.queryAllByRole('button', { name: T('ui.guide.moveup') })).toHaveLength(0)
  })

  it('offers no way up where Full helper is not possible', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE, facts: { ...FACTS_OS, has_supervisor: false, installation_type: 'Home Assistant Container' }, signed_in: true }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    expandAll()
    expect(screen.queryByRole('button', { name: T('ui.guide.moveup') })).toBeNull()
    expect(screen.getAllByText(T('ui.guide.needs_full_never')).length).toBeGreaterThan(0)
  })

  it('moving up goes to the access step', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true, can_visit: ['access'] }), {}, { strict: true })
    c.engine.setStep('connect', 'done')
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    expandAll()
    fireEvent.click((await screen.findAllByRole('button', { name: T('ui.guide.moveup') }))[0])
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('access'))
  })

  it('never offers a click the engine refuses: the move-up button shows only when access can be opened, and a sentence says what comes first otherwise', async () => {
    const cases: { name: string; state: ReturnType<typeof makeState>; button: boolean; sentence: 'wait' | 'never' | null }[] = [
      { name: 'welcome, nobody signed in', state: makeState('welcome'), button: false, sentence: 'wait' },
      { name: 'sign-in page, facts unknown', state: makeState('signin', { base_url: BASE }), button: false, sentence: 'wait' },
      { name: 'safety backup page, access not reachable yet', state: makeState('backup', { base_url: BASE, facts: FACTS_OS, signed_in: true }), button: false, sentence: 'wait' },
      { name: 'last page, access reachable', state: makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true, can_visit: ['access'] }), button: true, sentence: null },
      { name: 'the access page itself', state: makeState('access', { base_url: BASE, facts: FACTS_OS, signed_in: true }), button: true, sentence: null },
      { name: 'last page, a Home Assistant without Full helper', state: makeState('done', { base_url: BASE, facts: { ...FACTS_OS, has_supervisor: false }, signed_in: true, can_visit: ['access'] }), button: false, sentence: 'never' },
    ]
    for (const c of cases) {
      document.body.innerHTML = ''
      await renderApp(fakeClient(c.state))
      fireEvent.click(screen.getAllByRole('button', { name: T('ui.guide.prompts_title') })[0])
      await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
      expandAll()
      expect(screen.queryAllByRole('button', { name: T('ui.guide.moveup') }).length > 0, c.name).toBe(c.button)
      expect(screen.queryAllByText(T('ui.guide.needs_full_wait')).length > 0, `${c.name}: wait sentence`).toBe(c.sentence === 'wait')
      expect(screen.queryAllByText(T('ui.guide.needs_full_never')).length > 0, `${c.name}: never sentence`).toBe(c.sentence === 'never')
      // "at the level you have now" is said only to someone with a connection
      expect(document.body.textContent, c.name).not.toContain(T('ui.guide.needs_full_now'))
    }
  })

  it('says what the person\'s level cannot do only when an assistant is connected', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true, can_visit: ['access'] }))
    c.getJournal.mockResolvedValue({ entries: [{ id: 'c1', time: '2026-11-21T10:00:00Z', kind: 'config_file', target: '/x', text: 'x', params: { assistant_id: 'claude_code' }, undone: false }] })
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    await waitFor(() => expect(c.getJournal).toHaveBeenCalled())
    expandAll()
    expect((await screen.findAllByText(new RegExp(T('ui.guide.needs_full_now')))).length).toBeGreaterThan(0)
  })

  it('an idea page closes when the engine moves to another page by itself (the sign-in ended)', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    act(() => c.emit.state(makeState('signin', { base_url: BASE, signed_in: false })))
    expect(await screen.findByRole('heading', { level: 1, name: T('step.signin.title') })).toBeTruthy()
    expect(screen.queryByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })).toBeNull()
  })

  it('a program opened again after everything is done lands on Sign in, with the sentence about the restart', async () => {
    const c = fakeClient(finishedState({ steps: { ...finishedState().steps, done: 'done' } }))
    await renderApp(c)
    expect(await screen.findByRole('heading', { level: 1, name: T('step.signin.title') })).toBeTruthy()
    expect(screen.getByText(T('ui.signin.restart'))).toBeTruthy()
  })

  it('a finished set-up that was started again shows no banner on the idea pages: a restart lands on the last page', async () => {
    const c = fakeClient(finishedState({ can_visit: ['done'] }))
    await renderApp(c)
    fireEvent.click((await screen.findAllByRole('button', { name: T('ui.guide.prompts_title') }))[0])
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    expect(document.querySelector('.guide-finished')).toBeNull()
    expect(screen.queryByRole('button', { name: /what changed/i })).toBeNull()
  })

  it('knows when the set-up is finished', () => {
    expect(setupFinished(makeState('done'))).toBe(true)
    expect(setupFinished(makeState('connect'))).toBe(false)
  })

  it('is reachable from the rail at any step, and Back to the steps returns', async () => {
    const c = fakeClient(makeState('find'))
    await renderApp(c)
    expect(screen.getAllByText(T('ui.guide.rail_heading')).length).toBeGreaterThan(0)
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.guide.prompts_title') })[0])
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.guide.back_steps') }))
    expect(await screen.findByRole('heading', { level: 1, name: T('step.find.title') })).toBeTruthy()
  })

  it('while an idea page shows, the rail marks that entry and no step; a step in the rail closes the page', async () => {
    const c = fakeClient(makeState('find'), {}, { strict: true })
    await renderApp(c)
    const marked = () => Array.from(document.querySelectorAll('#rail-find, nav.rail [aria-current]')).filter((e) => e.getAttribute('aria-current'))
    expect(marked().map((e) => e.getAttribute('aria-current'))).toEqual(['step'])
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.guide.boards_title') })[0])
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.guide.boards_title') })).toBeTruthy()
    const rail = document.querySelector('nav.rail') as HTMLElement
    expect(Array.from(rail.querySelectorAll('[aria-current]')).map((e) => e.getAttribute('aria-current'))).toEqual(['page'])
    expect(within(rail).getByRole('button', { name: T('ui.guide.boards_title') }).getAttribute('aria-current')).toBe('page')
    expect(rail.querySelector('.rail-item.is-current')).toBeNull()
    expect(rail.textContent).not.toContain(T('ui.status.current'))
    // the other idea page takes over the mark
    fireEvent.click(within(rail).getByRole('button', { name: T('ui.guide.prompts_title') }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })).toBeTruthy()
    expect(Array.from(rail.querySelectorAll('[aria-current]')).map((e) => e.textContent)).toEqual([T('ui.guide.prompts_title')])
    // the step the engine is at is a way back, and clicking it closes the page without asking the engine
    fireEvent.click(within(rail).getByRole('button', { name: new RegExp(T('step.find.title')) }))
    expect(await screen.findByRole('heading', { level: 1, name: T('step.find.title') })).toBeTruthy()
    expect(c.goto).not.toHaveBeenCalled()
    expect(Array.from(document.querySelectorAll('nav.rail [aria-current]')).map((e) => e.getAttribute('aria-current'))).toEqual(['step'])
  })

  it('the language chooser and the colour switch are in the rail, with their labels, on every page', async () => {
    const c = fakeClient(makeState('find'))
    await renderApp(c)
    const pickers = document.querySelector('.side-pickers') as HTMLElement
    expect(within(pickers).getByLabelText(T('ui.common.language'))).toBeTruthy()
    expect(within(pickers).getByRole('group', { name: T('ui.theme.label') })).toBeTruthy()
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.guide.prompts_title') })[0])
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    expect(document.querySelector('.side-pickers')).toBeTruthy()
  })

  it('the Dashboard ideas page opens and shows the five boards', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE }))
    await renderApp(c)
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.guide.boards_title') })[0])
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.boards_title') })
    expect(screen.getAllByRole('img')).toHaveLength(5)
  })

  it('the report button saves a report, shows where it is and can show the folder', async () => {
    const c = fakeClient(makeState('find'))
    await renderApp(c)
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.report.button') })[0])
    const path = '/home/u/Downloads/plainhome-ai-connector-report-2026-11-23-2200.txt'
    expect((await screen.findAllByText(T('ui.report.saved', { path }))).length).toBeGreaterThan(0)
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.report.show') })[0])
    await waitFor(() => expect(c.showReport).toHaveBeenCalled())
    expect(c.saveReport).toHaveBeenCalledTimes(1)
  })
})

describe('Prompts: another Home Assistant', () => {
  it('an assistant connected to another Home Assistant does not make this one "connected"', async () => {
    const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, signed_in: true, can_visit: ['access'] }))
    c.getJournal.mockResolvedValue({ entries: [{ id: 'c1', time: '2026-11-21T10:00:00Z', kind: 'config_file', target: '/x', text: 'x', params: { assistant_id: 'claude_code', address: 'http://other.test:8123' }, undone: false }] })
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    await waitFor(() => expect(c.getJournal).toHaveBeenCalled())
    expandAll()
    expect(screen.queryAllByText(new RegExp(T('ui.guide.needs_full_now')))).toHaveLength(0)
  })
})
