// First load picks the browser's language when nobody has chosen one in this browser yet.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { LANG_FLAG } from './langpick.ts'
import { ApiError } from './api/client.ts'
import { fakeClient, makeCatalog, makeState, T } from './test/fixture.ts'
import { renderApp } from './test/render.tsx'

afterEach(() => {
  localStorage.clear()
  vi.unstubAllGlobals()
})

function stubLanguages(langs: string[]) {
  vi.stubGlobal('navigator', { ...navigator, languages: langs })
}

describe('browser language', () => {
  it('da-DK in the browser and English on the engine: switches to Danish and remembers it', async () => {
    stubLanguages(['da-DK', 'en'])
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    await waitFor(() => expect(c.setLang).toHaveBeenCalledWith('da'))
    await waitFor(() => expect(document.documentElement.lang).toBe('da'))
    expect(localStorage.getItem(LANG_FLAG)).toBeTruthy()
  })

  it('a language chosen before in this browser is kept', async () => {
    stubLanguages(['da-DK'])
    localStorage.setItem(LANG_FLAG, '1')
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    await screen.findByRole('heading', { level: 1 })
    expect(c.setLang).not.toHaveBeenCalled()
  })

  it('a failing language switch keeps the English state, sets the flag, and does not land on the error screen', async () => {
    stubLanguages(['da-DK'])
    const c = fakeClient(makeState('welcome'))
    c.setLang.mockRejectedValue(new ApiError(500, 'test.engine.error.unreachable'))
    const { heading } = await renderApp(c)
    expect(heading.textContent).toBe(T('welcome.heading'))
    expect(document.documentElement.lang).toBe('en')
    expect(localStorage.getItem(LANG_FLAG)).toBeTruthy()
  })

  it('a failing catalogue for the picked language also keeps English', async () => {
    stubLanguages(['da-DK'])
    const c = fakeClient(makeState('welcome'))
    c.getCatalog.mockImplementation(async (lang: string) => {
      if (lang === 'da') throw new ApiError(500, 'test.engine.error.unreachable')
      return makeCatalog(lang)
    })
    const { heading } = await renderApp(c)
    expect(heading.textContent).toBe(T('welcome.heading'))
    expect(localStorage.getItem(LANG_FLAG)).toBeTruthy()
  })

  it('storage that throws does not break the start', async () => {
    stubLanguages(['en'])
    const get = vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    const set = vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
      throw new Error('blocked')
    })
    const { heading } = await renderApp(fakeClient(makeState('welcome')))
    expect(heading.textContent).toBe(T('welcome.heading'))
    get.mockRestore()
    set.mockRestore()
  })

  it('a manual language choice sets the flag', async () => {
    stubLanguages(['en'])
    localStorage.setItem(LANG_FLAG, '1')
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    localStorage.clear()
    fireEvent.change(screen.getAllByLabelText(T('ui.common.language'))[0], { target: { value: 'da' } })
    await waitFor(() => expect(c.setLang).toHaveBeenCalledWith('da'))
    expect(localStorage.getItem(LANG_FLAG)).toBeTruthy()
  })

  it('a set-up already under way on English (chosen in the other window) is not switched by a second browser', async () => {
    stubLanguages(['da-DK'])
    const c = fakeClient(makeState('assistants'))
    await renderApp(c)
    await screen.findByRole('heading', { level: 1 })
    expect(c.setLang).not.toHaveBeenCalled()
    expect(document.documentElement.lang).toBe('en')
    expect(localStorage.getItem(LANG_FLAG)).toBeTruthy()
  })

  it('the engine already on Danish: no switch', async () => {
    stubLanguages(['sv-SE'])
    const c = fakeClient({ ...makeState('welcome'), lang: 'da' })
    await renderApp(c)
    await screen.findByRole('heading', { level: 1 })
    expect(c.setLang).not.toHaveBeenCalled()
  })

  it('no match: stays English', async () => {
    stubLanguages(['ja-JP'])
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    await screen.findByRole('heading', { level: 1 })
    expect(c.setLang).not.toHaveBeenCalled()
  })
})
