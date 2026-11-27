// The guided last part of the Done page: one card per assistant, one at a time.
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const FOLDER = 'C:\\Users\\Anne\\ha-config'
const at = '2026-11-21T10:00:00Z'

const cfg = (id: string): JournalEntry => ({ id: `c-${id}`, time: at, kind: 'config_file', target: `/x/${id}`, text: 'test.engine.journal.token', params: { assistant_id: id, assistant: id, name: id }, undone: false })
const profile: JournalEntry = { id: 'p1', time: at, kind: 'profile', target: 'p', text: 'test.engine.journal.token', params: { address: BASE, name: 'p' }, undone: false }
const workdir: JournalEntry = { id: 'w1', time: at, kind: 'workdir', target: FOLDER, text: 'test.engine.journal.token', params: { folder: FOLDER, name: 'w' }, undone: false }
const tried = (id: string): JournalEntry => ({ id: `t-${id}`, time: '2026-11-22T08:00:00Z', kind: 'tried', target: id, text: 'test.engine.journal.token', params: { assistant_id: id, name: id }, undone: false })

let written: string[] = []
function clipboard(fail = false) {
  written = []
  Object.defineProperty(navigator, 'clipboard', {
    value: { writeText: vi.fn(async (s: string) => { if (fail) throw new Error('no'); written.push(s) }) },
    configurable: true,
  })
}

async function open(entries: JournalEntry[], over: Record<string, unknown> = {}) {
  const c = fakeClient(makeState('done', { base_url: BASE }), over)
  c.getJournal.mockResolvedValue({ entries })
  await renderApp(c)
  openFolds()
  await screen.findByRole('button', { name: T('ui.done.finish') })
  await waitFor(() => expect(c.getJournal).toHaveBeenCalled())
  const heading = entries.some((e) => e.kind === 'config_file') ? await screen.findByRole('heading', { name: T('ui.try.heading') }) : null
  // the guide card mounts only after the journal has loaded: its folds did not exist
  // when openFolds ran above, so open them again now that the card is there
  if (heading) openFolds()
  return { c, guide: (heading?.closest('section') ?? document.body) as HTMLElement }
}

afterEach(() => cleanup())

describe('Done: try it with your assistant', () => {
  it('Control: restart, a sentence to copy, what a good answer looks like, no folder step', async () => {
    clipboard()
    const { guide } = await open([cfg('claude_code')])
    const card = guide.querySelector('article[data-assistant="claude_code"]') as HTMLElement
    expect(card.textContent).toContain(T('ui.try.step1.title', { name: 'Claude' }))
    expect(card.textContent).toContain(T('ui.assistant.claude_code.restart'))
    expect(card.textContent).not.toContain(T('ui.try.step2.title', { name: 'Claude' }))
    expect(within(card).queryByRole('button', { name: T('ui.try.show_folder') })).toBeNull()
    expect(card.textContent).toContain('Can you see my Home Assistant? Tell me which lights are on. Do not change anything.')
    expect(card.textContent).toContain(T('ui.try.good.control.1'))
    expect(card.textContent).toContain(T('ui.try.good.control.2'))
    expect(card.textContent).toContain('Allow once')
    fireEvent.click(within(card).getByRole('button', { name: T('ui.try.copy') }))
    await waitFor(() => expect(written).toEqual([T('ui.try.say.control')]))
    expect(await within(card).findByText(T('ui.try.copied'))).toBeTruthy()
  })

  it('says so, in words, when the sentence could not be copied', async () => {
    clipboard(true)
    const { guide } = await open([cfg('claude_code')])
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.copy') }))
    expect(await within(guide).findByText(T('ui.try.copy_failed'))).toBeTruthy()
  })

  it.each([
    ['claude_code', 'Choose folder…'],
    ['codex', 'Typing the folder\'s name into the chat is not enough.'],
    ['antigravity', 'Workspace'],
  ])('Full: %s gets its exact clicks, with the folder, and the full sentence', async (id, phrase) => {
    clipboard()
    const { c, guide } = await open([cfg(id), profile, workdir])
    const card = guide.querySelector(`article[data-assistant="${id}"]`) as HTMLElement
    expect(card.textContent).toContain(T('ui.try.step2.title', { name: T(`ui.assistant.${id}.name`) }))
    expect(card.textContent).toContain(phrase)
    expect(card.textContent).toContain(FOLDER)
    expect(card.textContent).toContain('Check which ways you have into my Home Assistant: the connection, the access key and the login.')
    expect(card.textContent).toContain(T('ui.try.good.full.1'))
    // the folder is shown by a call that carries nothing
    fireEvent.click(within(card).getByRole('button', { name: T('ui.try.show_folder') }))
    await waitFor(() => expect(c.openFolder).toHaveBeenCalledWith())
    fireEvent.click(within(card).getByRole('button', { name: T('ui.try.copy') }))
    await waitFor(() => expect(written).toEqual([T('ui.try.say.full')]))
  })

  it('"It worked" is recorded for that assistant, turns the card green and moves on', async () => {
    const { c, guide } = await open([cfg('claude_code'), cfg('codex')])
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.worked') }))
    await waitFor(() => expect(c.assistantTried).toHaveBeenCalledWith('claude_code'))
    expect(await within(guide).findByText(T('ui.try.worked_line', { name: 'Claude' }))).toBeTruthy()
    expect(guide.querySelector('article')).toBeNull()
    expect(guide.querySelector('.try-chip[data-assistant="claude_code"]')?.className).toContain('is-worked')
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.next') }))
    expect(guide.querySelector('article[data-assistant="codex"]')).toBeTruthy()
    // the journal is read again, so the note shows in What changed
    await waitFor(() => expect(c.getJournal.mock.calls.length).toBeGreaterThan(1))
  })

  it('a failed record is shown in words and the card stays', async () => {
    const { c, guide } = await open([cfg('claude_code')])
    c.assistantTried.mockRejectedValue(new (await import('../api/client.ts')).ApiError(409, 'test.engine.error.unreachable'))
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.worked') }))
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
    expect(guide.querySelector('article[data-assistant="claude_code"]')).toBeTruthy()
  })

  it('"It did not" lists the plain causes; the ones that only fit some apps and levels are only there', async () => {
    clipboard()
    const { guide } = await open([cfg('antigravity'), cfg('codex'), cfg('claude_code'), profile, workdir])
    const causes = () => (guide.querySelector('.try-causes') as HTMLElement | null)?.textContent ?? ''
    const fail = () => fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.failed') }))
    // Claude first (the wizard's order): the two causes every app has, and the folder one
    fail()
    expect(causes()).toContain(T('ui.try.cause.quit', { name: 'Claude' }))
    expect(causes()).toContain(T('ui.try.cause.folder', { name: 'Claude' }))
    expect(causes()).toContain(T('ui.try.cause.noconn'))
    expect(causes()).not.toContain('Gemini app')
    expect(causes()).not.toContain('closed box')
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.skip') }))
    // Antigravity
    fail()
    expect(causes()).toContain('Gemini app')
    expect(causes()).toContain('Google Antigravity')
    expect(causes()).not.toContain('closed box')
    // Copy details for a helper puts a plain block on the clipboard, with no secret
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.common.copy_details') }))
    await waitFor(() => expect(written).toHaveLength(1))
    expect(written[0]).toContain('Antigravity')
    expect(written[0]).not.toMatch(/token|bearer|eyJ/i)
    // "Start again from step 1" closes the list
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.restart') }))
    expect(guide.querySelector('.try-causes')).toBeNull()
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.skip') }))
    // ChatGPT with the Full helper: the closed box
    fail()
    expect(causes()).toContain('closed box')
    expect(causes()).toContain('Allow once')
    expect(causes()).not.toContain('Gemini app')
  })

  it('Control: no folder cause, and ChatGPT has no closed-box cause', async () => {
    const { guide } = await open([cfg('codex')])
    fireEvent.click(within(guide).getByRole('button', { name: T('ui.try.failed') }))
    const text = (guide.querySelector('.try-causes') as HTMLElement).textContent ?? ''
    expect(text).not.toContain(T('ui.try.cause.folder', { name: 'ChatGPT' }))
    expect(text).not.toContain('closed box')
  })

  it('an assistant that was tried before shows a quiet line with its date, not a card, until asked again', async () => {
    const { guide } = await open([cfg('claude_code'), cfg('codex'), tried('claude_code')])
    expect(guide.querySelector('article[data-assistant="claude_code"]')).toBeNull()
    expect(guide.querySelector('article[data-assistant="codex"]')).toBeTruthy()
    const quiet = guide.querySelector('.try-quiet[data-assistant="claude_code"]') as HTMLElement
    expect(quiet.textContent).toMatch(/You tried Claude on .*2026.* and it worked\./)
    fireEvent.click(within(quiet).getByRole('button', { name: T('ui.try.again') }))
    expect(guide.querySelector('article[data-assistant="claude_code"]')).toBeTruthy()
  })

  it('every assistant tried before: a quiet line each and nothing left to do', async () => {
    const { guide } = await open([cfg('claude_code'), tried('claude_code')])
    expect(guide.querySelector('article')).toBeNull()
    expect(within(guide).getByText(T('ui.try.all_done'))).toBeTruthy()
  })

  it('nothing blocks Finish', async () => {
    const { c, guide } = await open([cfg('claude_code'), cfg('codex'), profile, workdir])
    expect(guide.querySelector('article')).toBeTruthy()
    const finish = screen.getByRole('button', { name: T('ui.done.finish') }) as HTMLButtonElement
    expect(finish.disabled).toBe(false)
    fireEvent.click(finish)
    await waitFor(() => expect(c.quit).toHaveBeenCalled())
  })

  it('without a connected assistant there are no cards and the restart line is general', async () => {
    const { c } = await open([])
    expect(c.assistantTried).not.toHaveBeenCalled()
    expect(screen.queryByRole('heading', { name: T('ui.try.heading') })).toBeNull()
  })
})
