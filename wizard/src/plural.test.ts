// Plural forms follow each language's own rules: the same known counts as the Go table test
// (catalog/i18n_test.go), here against Intl.PluralRules, which the wizard uses in the browser.
import { describe, expect, it } from 'vitest'
import deUi from '../../catalog/locales/de/ui.json'
import plUi from '../../catalog/locales/pl/ui.json'
import enUi from '../../catalog/locales/en/ui.json'
import { makeI18n, makeT, pickPlural, pluralCategory, pluralKey } from './i18n.ts'

const CASES: Array<[string, number, string]> = [
  ['en', 1, 'one'], ['en', 2, 'other'], ['en', 0, 'other'],
  ['da', 1, 'one'], ['da', 2, 'other'],
  ['de', 1, 'one'], ['de', 2, 'other'], ['de', 0, 'other'],
  ['nl', 1, 'one'], ['nl', 2, 'other'],
  ['sv', 1, 'one'], ['sv', 5, 'other'],
  ['nb', 1, 'one'], ['nb', 5, 'other'],
  ['el', 1, 'one'], ['el', 2, 'other'],
  ['it', 1, 'one'], ['it', 2, 'other'],
  ['es', 1, 'one'], ['es', 2, 'other'],
  ['fr', 0, 'one'], ['fr', 1, 'one'], ['fr', 2, 'other'],
  ['pt', 0, 'one'], ['pt', 1, 'one'], ['pt', 2, 'other'],
  ['pl', 1, 'one'], ['pl', 2, 'few'], ['pl', 5, 'many'], ['pl', 12, 'many'], ['pl', 22, 'few'], ['pl', 25, 'many'], ['pl', 0, 'many'], ['pl', 112, 'many'],
  ['uk', 1, 'one'], ['uk', 2, 'few'], ['uk', 5, 'many'], ['uk', 11, 'many'], ['uk', 21, 'one'], ['uk', 22, 'few'], ['uk', 25, 'many'],
  ['zh', 1, 'other'], ['zh', 2, 'other'], ['zh', 0, 'other'],
]

describe('plural categories', () => {
  it.each(CASES)('%s %i is %s', (lang, n, want) => {
    expect(pluralCategory(lang, n)).toBe(want)
    expect(pluralKey('x', n, lang)).toBe(`x.${want}`)
  })
})

describe('choosing a form of a counted text', () => {
  const pl = { 'k.one': 'jedna rzecz', 'k.few': '{n} rzeczy (few)', 'k.many': '{n} rzeczy (many)', 'k.other': '{n} rzeczy (other)' }
  it('picks one, few and many for Polish', () => {
    expect(pickPlural(pl, 'pl', 'k', 1)).toBe('k.one')
    expect(pickPlural(pl, 'pl', 'k', 3)).toBe('k.few')
    expect(pickPlural(pl, 'pl', 'k', 5)).toBe('k.many')
    expect(pickPlural(pl, 'pl', 'k', 22)).toBe('k.few')
  })
  it('falls back to other when the language lacks a form, as English text does where a translation is out of date', () => {
    const texts = { 'k.one': 'one thing', 'k.other': '{n} things' }
    expect(pickPlural(texts, 'pl', 'k', 3)).toBe('k.other')
    expect(pickPlural(texts, 'pl', 'k', 5)).toBe('k.other')
    expect(pickPlural(texts, 'pl', 'k', 1)).toBe('k.one')
  })
  it('re-picks the form of an engine text by its count: the engine sends base.one or base.other', () => {
    const t = makeT({ ...pl, 'a.b': 'plain {count}' }, 'browser', 'pl')
    expect(t('k.other', { n: 2, count: 2 })).toBe('2 rzeczy (few)')
    expect(t('k.other', { n: 7, count: 7 })).toBe('7 rzeczy (many)')
    expect(t('k.one', { n: 1, count: 1 })).toBe('jedna rzecz')
    // a key that only ends in .other, with a count, and no other forms, is answered as itself
    expect(makeT({ 'ui.check.install.other': 'kind {count}' })('ui.check.install.other', { count: 3 })).toBe('kind 3')
  })
  it('tn uses the language of the page', () => {
    const i = makeI18n(pl, 'pl')
    expect(i.tn('k', 2, { n: 2 })).toBe('2 rzeczy (few)')
    expect(i.tn('k', 5, { n: 5 })).toBe('5 rzeczy (many)')
    expect(i.tn('k', 1, { n: 1 })).toBe('jedna rzecz')
  })
})

// The real German and Polish texts: the counted ones give the forms the language needs.
describe('the German and Polish catalogues', () => {
  const counted = (texts: Record<string, string>) => [...new Set(Object.keys(texts).filter((k) => k.endsWith('.one')).map((k) => k.slice(0, -4)))]
  it('German has one and other for every counted text, as English', () => {
    const bases = counted(enUi as Record<string, string>)
    expect(bases.length).toBeGreaterThan(5)
    for (const b of bases) {
      expect((deUi as Record<string, string>)[`${b}.one`], b).toBeTruthy()
      expect((deUi as Record<string, string>)[`${b}.other`], b).toBeTruthy()
      expect((deUi as Record<string, string>)[`${b}.few`], b).toBeUndefined()
    }
  })
  it('Polish has one, few, many and other for every counted text', () => {
    for (const b of counted(enUi as Record<string, string>)) {
      for (const f of ['one', 'few', 'many', 'other']) expect((plUi as Record<string, string>)[`${b}.${f}`], `${b}.${f}`).toBeTruthy()
    }
  })
  it('a counted Polish text reads right for 1, 2, 5 and 22', () => {
    const i = makeI18n({ ...(plUi as Record<string, string>) }, 'pl')
    expect(i.tn('ui.install.elapsed', 1, { n: 1 })).toBe('Minęła 1 minuta.')
    expect(i.tn('ui.install.elapsed', 2, { n: 2 })).toBe('Minęły 2 minuty.')
    expect(i.tn('ui.install.elapsed', 5, { n: 5 })).toBe('Minęło 5 minut.')
    expect(i.tn('ui.install.elapsed', 22, { n: 22 })).toBe('Minęły 22 minuty.')
  })
})
