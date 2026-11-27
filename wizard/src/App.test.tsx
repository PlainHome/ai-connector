import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from './api/client.ts'
import { fakeClient, makeCatalog, makeState, T } from './test/fixture.ts'
import { renderApp } from './test/render.tsx'

afterEach(() => {
  document.documentElement.lang = 'en'
  document.documentElement.removeAttribute('data-theme')
})

describe('App', () => {
  it('loads the state, then the catalogue for its language, and shows the current step', async () => {
    const c = fakeClient(makeState('welcome'))
    const { heading } = await renderApp(c)
    expect(c.getState).toHaveBeenCalled()
    expect(c.getCatalog).toHaveBeenCalledWith('en')
    expect(heading.textContent).toBe(T('welcome.heading'))
  })

  it('switching language reloads the catalogue and sets <html lang>', async () => {
    const c = fakeClient(makeState('welcome'))
    c.getCatalog.mockImplementation(async (lang: string) => makeCatalog(lang, lang === 'da' ? { 'welcome.heading': 'Dansk overskrift' } : {}))
    await renderApp(c)
    const select = screen.getAllByLabelText(T('ui.common.language'))[0]
    fireEvent.change(select, { target: { value: 'da' } })
    await waitFor(() => expect(document.documentElement.lang).toBe('da'))
    expect(c.setLang).toHaveBeenCalledWith('da')
    expect(c.getCatalog).toHaveBeenLastCalledWith('da')
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe('Dansk overskrift')
  })

  it('the root carries the stored theme; system sets none; the switch stores the choice', async () => {
    const c = fakeClient(makeState('welcome', { theme: 'dark' }))
    await renderApp(c)
    expect(document.documentElement.getAttribute('data-theme')).toBe('dark')
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.theme.light') })[0])
    await waitFor(() => expect(document.documentElement.getAttribute('data-theme')).toBe('light'))
    expect(c.setTheme).toHaveBeenCalledWith('light')
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.theme.system') })[0])
    await waitFor(() => expect(document.documentElement.hasAttribute('data-theme')).toBe(false))
  })

  it('does not crash on a missing text key', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const c = fakeClient(makeState('welcome'))
    const cat = makeCatalog()
    delete cat.texts['welcome.heading']
    c.getCatalog.mockResolvedValue(cat)
    const { heading } = await renderApp(c)
    expect(heading.textContent).toBe('[[welcome.heading]]')
    warn.mockRestore()
  })

  it('says plainly when the program is no longer running', async () => {
    const c = fakeClient(makeState('welcome'))
    c.getState.mockRejectedValue(new ApiError(0, 'error.network'))
    await renderApp(c).catch(() => undefined)
    expect(await screen.findByText(T('error.network'))).toBeTruthy()
  })

  it('follows state events from the engine', async () => {
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    act(() => c.emit.state(makeState('access')))
    expect((await screen.findByRole('heading', { level: 1 })).textContent).toBe(T('step.access.title'))
  })

  it('shows the engine refusing a step in plain words, with nothing technical on screen', async () => {
    const c = fakeClient(makeState('welcome'))
    c.goto.mockRejectedValue(new ApiError(409, 'test.engine.error.unreachable', 'POST /api/goto 409'))
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('welcome.start') }))
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByText(T('test.engine.error.unreachable'))).toBeTruthy()
    expect(within(alert).getByRole('button', { name: T('ui.common.copy_details') })).toBeTruthy()
    const text = alert.textContent ?? ''
    expect(text).not.toMatch(/409|POST|\/api|test\.engine|Technical|Status/)
  })

  it('progress rail marks the current step', async () => {
    await renderApp(fakeClient(makeState('check')))
    const rail = screen.getAllByRole('navigation', { name: T('ui.common.progress_label') })[0]
    const current = rail.querySelector('[aria-current="step"]')
    expect(current?.textContent).toContain(T('step.check.title'))
  })

  it('an unknown step shows an error and a way back to the last known step', async () => {
    const st = makeState('check')
    const c = fakeClient({ ...st, current: 'nonsense' as never })
    await renderApp(c)
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(T('ui.unknown.heading'))
    fireEvent.click(screen.getByRole('button', { name: T('ui.unknown.back', { step: T('step.check.title') }) }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('check'))
  })

  it('an unknown step makes no empty text-key lookup and no "Step 0" line', async () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const c = fakeClient({ ...makeState('check'), current: 'nonsense' as never })
    await renderApp(c)
    const label = document.querySelector('.compact-label') as HTMLElement
    expect(label.textContent).toBe(T('ui.unknown.heading'))
    expect(warn.mock.calls.filter((a) => String(a[0]).startsWith('missing text key'))).toEqual([])
    warn.mockRestore()
  })

  it('re-reads the state after the event stream broke', async () => {
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    expect(c.getState).toHaveBeenCalledTimes(1)
    c.getState.mockResolvedValue(makeState('access'))
    act(() => c.emit.error())
    await waitFor(() => expect(c.getState).toHaveBeenCalledTimes(2), { timeout: 3000 })
    expect((await screen.findByRole('heading', { level: 1 })).textContent).toBe(T('step.access.title'))
  })

  it('a session the server no longer knows (401/403 at start) gets a full-page message', async () => {
    for (const status of [401, 403]) {
      const c = fakeClient(makeState('welcome'))
      c.getState.mockRejectedValue(new ApiError(status, 'error.forbidden'))
      const { unmount } = await renderApp(c)
      expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(T('ui.session.heading'))
      expect(screen.getByText(T('ui.session.body'))).toBeTruthy()
      unmount()
    }
  })
})
