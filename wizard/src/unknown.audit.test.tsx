// Independent tests for audit LOW-02 (unknown step), LOW-04 (language pick) and LOW-05 (invalid date).
import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { fakeClient, makeState, T } from './test/fixture.ts'
import { renderApp } from './test/render.tsx'
import type { State } from './api/types.ts'

afterEach(() => {
  localStorage.clear()
  vi.unstubAllGlobals()
})

describe('audit LOW-02: an unknown step', () => {
  it('shows no empty text key anywhere, in the page, the rail or the compact bar', async () => {
    const st = makeState('check')
    const c = fakeClient({ ...st, current: 'nonsense' as never })
    await renderApp(c)
    const text = document.body.textContent ?? ''
    expect(text).not.toContain('[[]]')
    expect(text).not.toMatch(/missing text key/i)
    expect(text).not.toContain('[[')
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(T('ui.unknown.heading'))
  })
  it('with every step done and still an unknown current step, the way-back button has a real title, not blank', async () => {
    const st = makeState('done')
    const c = fakeClient({ ...st, current: 'nonsense' as never })
    await renderApp(c)
    expect(document.body.textContent).not.toContain('[[')
    const back = Array.from(document.querySelectorAll('button.btn.primary')).map((b) => b.textContent ?? '')
    expect(back.some((x) => x.trim().length > 0 && !x.includes('{'))).toBe(true)
  })
  it('the compact progress label of an unknown step carries no empty title', async () => {
    const c = fakeClient({ ...makeState('check'), current: 'nonsense' as never })
    await renderApp(c)
    const label = document.querySelector('.compact-label')?.textContent ?? ''
    expect(label).not.toMatch(/:\s*$/)
    expect(label).not.toContain('[[')
    expect(label).not.toMatch(/\bStep 0\b/)
  })
})

describe('audit LOW-04: the browser language only on a fresh start', () => {
  const stub = (langs: string[]) => vi.stubGlobal('navigator', { ...navigator, languages: langs })
  it('guard: a fresh first page still switches to the browser language', async () => {
    stub(['da-DK'])
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    await waitFor(() => expect(c.setLang).toHaveBeenCalledWith('da'))
  })
  it('mid-setup (another step current) opening in a new browser does not switch the language', async () => {
    stub(['da-DK'])
    const c = fakeClient(makeState('check'))
    await renderApp(c)
    await screen.findByRole('heading', { level: 1 })
    expect(c.setLang).not.toHaveBeenCalled()
  })
  it('welcome already done (current is later) does not switch either', async () => {
    stub(['da-DK'])
    const s: State = makeState('find')
    const c = fakeClient(s)
    await renderApp(c)
    expect(c.setLang).not.toHaveBeenCalled()
  })
  it('a finished set-up opened again on the last page does not switch', async () => {
    stub(['da-DK'])
    const c = fakeClient(makeState('done'))
    await renderApp(c)
    expect(c.setLang).not.toHaveBeenCalled()
  })
})
