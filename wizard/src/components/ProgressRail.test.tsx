import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { STEP_IDS } from '../api/types.ts'
import { fakeClient, makeCatalog, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const rail = () => document.querySelector('.rail') as HTMLElement
const railHas = (title: string) => !!rail()?.textContent?.includes(title)
const rows = () => Array.from(rail().querySelectorAll('li.rail-item'))

describe('Progress rail and the optional install step', () => {
  it('always shows the install step as the first row, marked optional when it is skipped', async () => {
    await renderApp(fakeClient(makeState('find', { steps: { ...makeState('find').steps, install: 'skipped' } })))
    expect(rows()).toHaveLength(STEP_IDS.length)
    expect(rows()[0].id).toBe('rail-welcome')
    expect(rows()[1].id).toBe('rail-install')
    expect(rows()[1].textContent).toContain(T('ui.rail.optional'))
    expect(rows()[1].textContent).not.toContain(T('ui.status.skipped'))
  })
  it('is a link from any step, with the word optional', async () => {
    const client = fakeClient(makeState('signin', { steps: { ...makeState('signin').steps, install: 'todo' }, can_visit: ['welcome', 'install', 'find'] }))
    await renderApp(client)
    const link = rows()[1].querySelector('button.rail-link') as HTMLButtonElement
    expect(link).not.toBeNull()
    expect(rows()[1].textContent).toContain(T('ui.rail.optional'))
    link.click()
    await screen.findByRole('heading', { level: 1, name: T('step.install.title') })
    expect(client.goto).toHaveBeenCalledWith('install')
  })
  it('is not a link and not optional while it is the current step', async () => {
    await renderApp(fakeClient(makeState('install')))
    expect(rows()[1].querySelector('button.rail-link')).toBeNull()
    expect(rows()[1].textContent).not.toContain(T('ui.rail.optional'))
    expect(railHas(T('step.install.title'))).toBe(true)
  })
  it('is shown as done, not optional, and still a link, once it was done', async () => {
    await renderApp(fakeClient(makeState('find', { steps: { ...makeState('find').steps, install: 'done' }, can_visit: ['welcome', 'install'] })))
    expect(rows()[1].textContent).not.toContain(T('ui.rail.optional'))
    expect(rows()[1].querySelector('button.rail-link')).not.toBeNull()
  })
  it('lets a person go back to the step that is next to do after a side trip', async () => {
    const steps = { ...makeState('install').steps, welcome: 'done', find: 'done', signin: 'todo' } as ReturnType<typeof makeState>['steps']
    await renderApp(fakeClient(makeState('install', { steps, can_visit: ['welcome', 'find', 'signin'] })))
    expect(rows().find((r) => r.id === 'rail-signin')?.querySelector('button.rail-link')).not.toBeNull()
    expect(rows().find((r) => r.id === 'rail-check')?.querySelector('button.rail-link')).toBeNull()
  })
  it('does not count the optional row in "step n of total" while it is neither current nor done', async () => {
    await renderApp(fakeClient(makeState('find', { steps: { ...makeState('find').steps, install: 'skipped' } })))
    const label = document.querySelector('.compact-label')?.textContent
    expect(label).toBe(T('ui.common.step_of', { n: 2, total: STEP_IDS.length - 1, title: T('step.find.title') }))
  })
  it('counts it while it is current', async () => {
    await renderApp(fakeClient(makeState('install')))
    const label = document.querySelector('.compact-label')?.textContent
    expect(label).toBe(T('ui.common.step_of', { n: 2, total: STEP_IDS.length, title: T('step.install.title') }))
  })
})

describe('Version and window texts in the rail foot', () => {
  it('shows the program version', async () => {
    await renderApp(fakeClient(makeState('find')))
    expect(document.querySelector('.side-note')?.textContent).toContain(T('ui.rail.version', { version: '0.3.0-test' }))
  })
  it('says the tab text in a browser (on the last page, behind Details)', async () => {
    await renderApp(fakeClient(makeState('done')))
    openFolds()
    expect(document.getElementById('main')?.textContent).toContain(T('ui.common.stops_note'))
  })
  it('says the window text in a window', async () => {
    await renderApp(fakeClient(makeState('done'), { getCatalog: async (l: string) => makeCatalog(l, {}, 'window') }))
    openFolds()
    const text = document.getElementById('main')?.textContent ?? ''
    expect(text).toContain(T('ui.common.stops_note.window'))
    expect(text).not.toContain(T('ui.common.stops_note'))
  })
  it('uses the window variant on the sign-in page', async () => {
    await renderApp(fakeClient(makeState('signin'), { getCatalog: async (l: string) => makeCatalog(l, {}, 'window') }))
    expect(document.body.textContent).toContain(T('ui.signin.how.1.window'))
    expect(document.body.textContent).not.toContain(T('ui.signin.how.1'))
  })
})

describe('Progress rail never offers a click the engine refuses', () => {
  const link = (id: string) => rows().find((r) => r.id === `rail-${id}`)?.querySelector('button.rail-link') ?? null
  const signedOutLater = () => {
    // as after a restart: earlier steps and the later ones stay done, nobody is signed in
    const base = makeState('signin')
    const steps = { ...base.steps, welcome: 'done', install: 'skipped', find: 'done', check: 'done', backup: 'done', assistants: 'done' } as typeof base.steps
    return { steps, can_visit: ['welcome', 'install', 'find'] as typeof base.can_visit, signed_in: false }
  }
  it('signed out: later done steps are plain text, earlier ones are links', async () => {
    await renderApp(fakeClient(makeState('signin', signedOutLater())))
    expect(link('backup')).toBeNull()
    expect(link('assistants')).toBeNull()
    expect(link('find')).not.toBeNull()
    // still shown as done
    expect(rows().find((r) => r.id === 'rail-backup')?.className).toContain('is-done')
  })
  it('signed in: the same done steps are links', async () => {
    const o = signedOutLater()
    await renderApp(fakeClient(makeState('signin', { ...o, signed_in: true, can_visit: [...o.can_visit, 'check', 'backup', 'assistants'] })))
    expect(link('backup')).not.toBeNull()
    expect(link('assistants')).not.toBeNull()
  })
  it('says why the person is on the sign-in page after a restart', async () => {
    await renderApp(fakeClient(makeState('signin', signedOutLater())))
    expect(screen.getByText(T('ui.signin.resumed'))).toBeTruthy()
  })
  it('shows a refused click in the main column, not in the rail', async () => {
    const o = signedOutLater()
    const client = fakeClient(makeState('signin', { ...o, can_visit: ['welcome', 'install', 'find', 'backup'] }))
    client.goto.mockRejectedValue(new (await import('../api/client.ts')).ApiError(409, 'test.engine.error.not_reachable'))
    await renderApp(client)
    ;(link('backup') as HTMLButtonElement).click()
    const alert = await screen.findByRole('alert')
    expect(rail().contains(alert)).toBe(false)
    expect(document.querySelector('main')?.contains(alert)).toBe(true)
  })
})
