// Independent test for audit MED-08 on the First prompts page.
import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const cfg = (address: string | null): JournalEntry => ({
  id: 'c1', time: '2026-11-21T10:00:00Z', kind: 'config_file', target: '/x', text: 'test.engine.journal.token',
  params: { assistant_id: 'codex', name: 'c', ...(address === null ? {} : { address }) }, undone: false,
})

async function openPrompts(entries: JournalEntry[]) {
  const c = fakeClient(makeState('done', { base_url: BASE }))
  c.getJournal.mockResolvedValue({ entries })
  await renderApp(c)
  fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
  await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
  // the journal arrives after the page: wait for the request and let its answer be applied
  await waitFor(() => expect(c.getJournal).toHaveBeenCalled())
  await act(async () => { await Promise.resolve() })
  for (const b of document.querySelectorAll<HTMLButtonElement>('button.fold-btn[aria-expanded="false"]')) fireEvent.click(b)
  for (const b of document.querySelectorAll<HTMLButtonElement>('button.idea-toggle[aria-expanded="false"]')) fireEvent.click(b)
  return c
}
const now = () => document.body.textContent?.includes(T('ui.guide.needs_full_now')) ?? false

describe('audit MED-08: Prompts', () => {
  it('guard: connected here, without Full helper: the page says what the level cannot do', async () => {
    await openPrompts([cfg(BASE)])
    await waitFor(() => expect(now()).toBe(true))
  })
  it('connected only to another Home Assistant: the page does not claim a connection here', async () => {
    await openPrompts([cfg('http://other.test:8123')])
    expect(now()).toBe(false)
  })
  it('guard: an entry without an address (older state file) counts as connected', async () => {
    await openPrompts([cfg(null)])
    await waitFor(() => expect(now()).toBe(true))
  })
})
