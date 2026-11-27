// Every word on screen comes from Catalog.texts through t(). A missing key is
// rendered as the key itself, wrapped so it is visibly wrong, and warned about
// once in the console; it never throws.
import { createContext, useContext } from 'react'

export type Params = Record<string, string | number>
export type T = (key: string, params?: Params) => string

const warned = new Set<string>()

export function missing(key: string): string {
  if (!warned.has(key)) {
    warned.add(key)
    console.warn(`missing text key: ${key}`)
  }
  return `[[${key}]]`
}

/** True under the test runner: a missing value is a bug to find, not to hide. */
const strict = typeof import.meta !== 'undefined' && (import.meta as { env?: { MODE?: string } }).env?.MODE === 'test'

/** Tidies what is left of a sentence after a missing value was removed. */
function tidy(text: string): string {
  return text
    .replace(/(["“”«»„])\s*\1/g, '')
    .replace(/»\s*«|“\s*”|„\s*“|„\s*”|‚\s*‘/g, '')
    .replace(/\(\s*\)/g, '')
    .replace(/[ \t]{2,}/g, ' ')
    .replace(/\s+([,.;:!?])/g, '$1')
    .trim()
}

/**
 * Fills {name} placeholders. A placeholder with no value is never shown raw:
 * in the program it is replaced by nothing and the sentence is tidied; under
 * the test runner it throws, so that a missing parameter is found by a test.
 */
export function format(text: string, params?: Params, throwOnMissing = strict): string {
  let missingName = ''
  const out = text.replace(/\{([A-Za-z0-9_]+)\}/g, (_m, name: string) => {
    if (params && Object.prototype.hasOwnProperty.call(params, name)) return String(params[name])
    missingName = missingName || name
    return ''
  })
  if (!missingName) return out
  if (throwOnMissing) throw new Error(`text has no value for {${missingName}}: ${text}`)
  return tidy(out)
}

/** Suffix of the variant of a text used inside the program's own window. */
export const WINDOW_SUFFIX = '.window'

/** The plural category (zero, one, two, few, many, other) of a whole number in a language. */
export function pluralCategory(lang: string, n: number): string {
  try {
    return new Intl.PluralRules(lang).select(n)
  } catch {
    return n === 1 ? 'one' : 'other'
  }
}

/**
 * The key of the form of a counted text that the language uses for n: base.one,
 * base.few, base.many, base.other. A form the language lacks falls back to
 * base.other, and a language whose texts are English where it is out of date
 * has the English forms there.
 */
export function pickPlural(texts: Record<string, string>, lang: string, base: string, n: number, shell = 'browser'): string {
  const has = (k: string) => texts[k] !== undefined || (shell === 'window' && texts[k + WINDOW_SUFFIX] !== undefined)
  for (const cat of [pluralCategory(lang, n), 'other']) {
    if (has(`${base}.${cat}`)) return `${base}.${cat}`
  }
  return `${base}.${pluralCategory(lang, n)}` // none exists: the caller reports it as missing
}

/** The part of a key before .one or .other, or null for another key. */
function pluralBase(key: string): string | null {
  const m = /^(.*)\.(one|other)$/.exec(key)
  return m ? m[1] : null
}

/**
 * The text lookup. In a window of the program's own, a key with a `.window`
 * variant is answered with the variant; everywhere else with the key itself.
 * The engine sends a counted text as base.one or base.other together with a
 * `count`; the form is chosen again here by the page's language, so that a
 * language with more forms (Polish: one, few, many, other) gets the right one.
 */
export function makeT(texts: Record<string, string>, shell = 'browser', lang = 'en'): T {
  return (key, params) => {
    let k = key
    const base = pluralBase(key)
    if (base !== null && params && Object.prototype.hasOwnProperty.call(params, 'count')) {
      const n = Number(params.count)
      if (Number.isInteger(n)) k = pickPlural(texts, lang, base, n, shell)
    }
    const text = (shell === 'window' ? texts[k + WINDOW_SUFFIX] : undefined) ?? texts[k]
    if (text === undefined) return missing(key)
    return format(text, params)
  }
}

/** Keys that start with prefix, in natural order (1, 2, 10, then words). */
export function keysWithPrefix(texts: Record<string, string>, prefix: string): string[] {
  return Object.keys(texts)
    .filter((k) => k.startsWith(prefix) && k !== `${prefix}heading` && !k.endsWith(WINDOW_SUFFIX))
    .sort((a, b) => a.localeCompare(b, 'en', { numeric: true }))
}

/** Plural pick for a language, with no texts to check against: base + the category. */
export function pluralKey(base: string, n: number, lang = 'en'): string {
  return `${base}.${pluralCategory(lang, n)}`
}

export interface I18n {
  t: T
  /** t() of the plural form of base chosen by n. */
  tn: (base: string, n: number, params?: Params) => string
  /** True when the catalogue has this key. */
  has: (key: string) => boolean
  texts: Record<string, string>
  lang: string
  /** "window" or "browser": see Catalog.shell. */
  shell: string
}

export const I18nContext = createContext<I18n>({
  t: (key) => missing(key),
  tn: (base, n) => missing(pluralKey(base, n)),
  has: () => false,
  texts: {},
  lang: 'en',
  shell: 'browser',
})

export function useI18n(): I18n {
  return useContext(I18nContext)
}

export function makeI18n(texts: Record<string, string>, lang: string, shell = 'browser'): I18n {
  const t = makeT(texts, shell, lang)
  return { t, tn: (base, n, params) => t(pickPlural(texts, lang, base, n, shell), params), has: (k) => texts[k] !== undefined, texts, lang, shell }
}
