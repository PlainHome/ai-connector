// The first visit starts in the browser's language. A flag in this browser
// remembers that a language was set (by hand or by this pick), so a user who
// then chooses English keeps English. Storage can be missing or blocked:
// every access is guarded, and without it the pick simply happens again.
import type { Language } from './api/types.ts'

export const LANG_FLAG = 'plainhome-ai-connector.lang-chosen'

export function langChosen(): boolean {
  try {
    return window.localStorage.getItem(LANG_FLAG) !== null
  } catch {
    return false
  }
}

export function markLangChosen(): void {
  try {
    window.localStorage.setItem(LANG_FLAG, '1')
  } catch {
    // storage blocked: nothing to remember
  }
}

/**
 * The language code of the page's catalogue for a browser or system language code, lower-cased,
 * or null when there is none to offer. Norwegian ("no", "nn", "nb-NO") is Bokmål; Chinese written
 * for mainland China and Singapore ("zh", "zh-CN", "zh-SG", "zh-Hans...") is Simplified Chinese
 * ("zh-Hans"), while Traditional Chinese (zh-TW, zh-HK, zh-Hant...) is not offered and is never
 * answered with Simplified; "pt-BR", "pt-PT" are Portuguese ("pt").
 */
export function languageAlias(code: string): string[] {
  const full = code.toLowerCase().replace('_', '-')
  const base = full.split('-')[0]
  if (base === 'no' || base === 'nn' || base === 'nb') return ['nb']
  if (base === 'zh') {
    if (/^zh-(tw|hk|mo|hant)/.test(full)) return []
    return ['zh-hans']
  }
  return full === base ? [full] : [full, base]
}

/** The first browser language with an available match ("da-DK" -> "da", "no" -> "nb"), or null. The code is the catalogue's own spelling. */
export function browserLang(available: Language[]): string | null {
  const byLower = new Map(available.map((l) => [l.code.toLowerCase(), l.code]))
  const wanted = typeof navigator !== 'undefined' ? (navigator.languages ?? [navigator.language]) : []
  for (const w of wanted) {
    if (!w) continue
    for (const c of languageAlias(w)) {
      const hit = byLower.get(c)
      if (hit) return hit
    }
  }
  return null
}
