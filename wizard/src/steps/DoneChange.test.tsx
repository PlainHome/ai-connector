// The last page: three buttons to change something, each shown only when the engine allows the step.
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import type { StepId } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

afterEach(() => cleanup())

async function open(canVisit: StepId[]) {
  const c = fakeClient(makeState('done', { base_url: BASE, signed_in: true, can_visit: canVisit }))
  c.getJournal.mockResolvedValue({ entries: [] })
  await renderApp(c)
  openFolds()
  await screen.findByRole('button', { name: T('ui.done.finish') })
  return c
}

describe('Done: change something', () => {
  it.each([
    ['backups', 'ui.done.change_backups'],
    ['access', 'ui.done.change_access'],
    ['assistants', 'ui.done.add_assistant'],
  ])('the button for %s goes straight to its step with the engine', async (step, key) => {
    const c = await open(['backups', 'access', 'assistants'])
    fireEvent.click(screen.getByRole('button', { name: T(key) }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith(step))
  })

  it('a button shows only when the engine lists its step', async () => {
    await open(['access'])
    expect(screen.queryByRole('button', { name: T('ui.done.change_backups') })).toBeNull()
    expect(screen.getByRole('button', { name: T('ui.done.change_access') })).toBeTruthy()
    expect(screen.queryByRole('button', { name: T('ui.done.add_assistant') })).toBeNull()
  })

  it('none shows when none can be visited', async () => {
    await open([])
    expect(screen.queryByText(T('ui.done.change_heading'))).toBeNull()
  })

  it('behind an idea page the rail does not show the last page as done', async () => {
    const base = makeState('done', { base_url: BASE, signed_in: true, can_visit: ['access'] })
    const c = fakeClient({ ...base, steps: { ...base.steps, done: 'done' } })
    c.getJournal.mockResolvedValue({ entries: [] })
    await renderApp(c)
    openFolds()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
    await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    const rail = screen.getAllByRole('navigation', { name: T('ui.common.progress_label') })[0]
    const item = rail.querySelector('#rail-done') as HTMLElement
    expect(item.querySelector('.node-todo')).not.toBeNull()
    expect(item.querySelector('.node-done')).toBeNull()
  })
})
