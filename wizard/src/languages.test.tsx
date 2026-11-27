// The language picker lists every language under its own name, and a language that no native
// speaker has read shows one quiet line in that language and in English.
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import deSteps from '../../catalog/locales/de/steps.json'
import deUi from '../../catalog/locales/de/ui.json'
import { LANG_FLAG, browserLang, languageAlias } from './langpick.ts'
import { fakeClient, makeCatalog, makeState, T } from './test/fixture.ts'
import { renderApp } from './test/render.tsx'

afterEach(() => localStorage.clear())

const LANGS = [
  { code: 'en', name: 'English', reviewed: true },
  { code: 'da', name: 'Dansk', reviewed: false },
  { code: 'de', name: 'Deutsch', reviewed: false },
  { code: 'pl', name: 'Polski', reviewed: false },
]

function clientWithGerman(lang: string) {
  localStorage.setItem(LANG_FLAG, '1')
  const c = fakeClient(makeState('welcome', { lang }))
  c.getCatalog.mockImplementation(async (l: string) => {
    const cat = makeCatalog(l, l === 'de' ? { ...deSteps, ...deUi } : {})
    return { ...cat, languages: LANGS }
  })
  return c
}

describe('language picker', () => {
  it('lists every language under its own name', async () => {
    await renderApp(clientWithGerman('en'))
    const select = (await screen.findAllByRole('combobox'))[0]
    const names = within(select).getAllByRole('option').map((o) => o.textContent)
    expect(names).toEqual(['English', 'Dansk', 'Deutsch', 'Polski'])
    expect(within(select).getByRole('option', { name: 'Deutsch' }).getAttribute('lang')).toBe('de')
  })

  it('English shows no note', async () => {
    await renderApp(clientWithGerman('en'))
    await screen.findAllByRole('combobox')
    expect(screen.queryByText(T('ui.common.unreviewed'))).toBeNull()
  })

  it('German, not yet read by a native speaker, shows the note in German and in English', async () => {
    const c = clientWithGerman('de')
    await renderApp(c)
    // in the rail and at the foot of a narrow page
    const german = await screen.findAllByText(deUi['ui.common.unreviewed'])
    expect(german.length).toBeGreaterThan(0)
    expect(german[0].getAttribute('lang')).toBe('de')
    const english = screen.getAllByText('Machine translated; not yet read by a native speaker. If something is unclear, switch to English.')
    expect(english[0].getAttribute('lang')).toBe('en')
    expect(deUi['ui.common.unreviewed_english']).toBe(T('ui.common.unreviewed'))
  })

  it('the note is on every page, not only on Welcome (a wizard often resumes elsewhere)', async () => {
    localStorage.setItem(LANG_FLAG, '1')
    const c = fakeClient(makeState('signin', { lang: 'de' }))
    c.getCatalog.mockImplementation(async (l: string) => ({ ...makeCatalog(l, l === 'de' ? { ...deSteps, ...deUi } : {}), languages: LANGS }))
    await renderApp(c)
    expect((await screen.findAllByText(deUi['ui.common.unreviewed'])).length).toBeGreaterThan(0)
  })

  it('choosing German asks the engine for German and shows German texts', async () => {
    const c = clientWithGerman('en')
    await renderApp(c)
    const select = (await screen.findAllByRole('combobox'))[0]
    fireEvent.change(select, { target: { value: 'de' } })
    await waitFor(() => expect(c.setLang).toHaveBeenCalledWith('de'))
    await screen.findByText(deSteps['welcome.heading'])
  })
})

describe('the first-run language', () => {
  it('follows the system language when it is one of the available ones', () => {
    const stub = (langs: string[]) => Object.defineProperty(navigator, 'languages', { value: langs, configurable: true })
    stub(['de-AT', 'en'])
    expect(browserLang(LANGS)).toBe('de')
    stub(['pl-PL'])
    expect(browserLang(LANGS)).toBe('pl')
    stub(['fr-FR', 'pl'])
    expect(browserLang(LANGS)).toBe('pl')
    stub(['fr-FR'])
    expect(browserLang(LANGS)).toBeNull()
  })
})

describe('system language codes for the languages that come later', () => {
  const later = ['en', 'da', 'de', 'pl', 'nl', 'fr', 'es', 'it', 'pt', 'uk', 'sv', 'nb', 'el', 'zh-Hans'].map((code) => ({ code, name: code, reviewed: false }))
  const stub = (langs: string[]) => Object.defineProperty(navigator, 'languages', { value: langs, configurable: true })
  it.each([
    ['no', 'nb'], ['nn', 'nb'], ['nb-NO', 'nb'], ['nn-NO', 'nb'], ['no-NO', 'nb'],
    ['zh', 'zh-Hans'], ['zh-CN', 'zh-Hans'], ['zh-SG', 'zh-Hans'], ['zh-Hans', 'zh-Hans'], ['zh-Hans-CN', 'zh-Hans'],
    ['pt-BR', 'pt'], ['pt-PT', 'pt'], ['pt', 'pt'], ['uk-UA', 'uk'], ['el-GR', 'el'], ['sv-SE', 'sv'], ['fr-CA', 'fr'],
  ])('%s chooses %s', (code, want) => {
    stub([code])
    expect(browserLang(later)).toBe(want)
  })
  it('Traditional Chinese is never answered with Simplified; the next language wins', () => {
    for (const c of ['zh-TW', 'zh-HK', 'zh-Hant', 'zh-Hant-TW']) {
      expect(languageAlias(c)).toEqual([])
      stub([c, 'de'])
      expect(browserLang(later)).toBe('de')
    }
  })
  it('without those folders the codes find nothing', () => {
    stub(['no', 'zh-CN'])
    expect(browserLang(LANGS)).toBeNull()
  })
})
