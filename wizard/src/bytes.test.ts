import { describe, expect, it } from 'vitest'
import { formatBytes } from './bytes.ts'

describe('formatBytes', () => {
  it('uses SI units (1000), one decimal, in the page language', () => {
    expect(formatBytes(0, 'en')).toBe('0 byte')
    expect(formatBytes(999, 'en')).toBe('999 byte')
    expect(formatBytes(1000, 'en')).toBe('1 kB')
    expect(formatBytes(123_400_000, 'en')).toBe('123.4 MB')
    expect(formatBytes(2_500_000_000, 'en')).toBe('2.5 GB')
    expect(formatBytes(123_400_000, 'da')).toBe('123,4 MB')
  })

  // The same rows as the Go side (catalog.FormatSize, catalog/i18n_test.go): a size reads the same
  // whether the program or the page wrote it.
  it('writes the decimal the way the language does, like the program does', () => {
    expect(formatBytes(994_500_000, 'en')).toBe('994.5 MB')
    expect(formatBytes(994_500_000, 'de')).toBe('994,5 MB')
    expect(formatBytes(994_500_000, 'pl')).toBe('994,5 MB')
    expect(formatBytes(994_500_000, 'zh')).toBe('994.5 MB')
    expect(formatBytes(1_500, 'pl')).toBe('1,5 kB')
    expect(formatBytes(994_500_000, 'fr')).toBe('994,5\u202fMo')
    expect(formatBytes(1_500, 'fr')).toBe('1,5\u202fko')
    expect(formatBytes(994_500_000, 'uk')).toBe('994,5 МБ')
    expect(formatBytes(994_500_000, 'zh-Hans')).toBe('994.5 MB')
    expect(formatBytes(999, 'de')).toBe('999 Byte')
    expect(formatBytes(999, 'en')).toBe('999 byte')
    expect(formatBytes(999, 'fr')).toBe('999\u202fo')
    expect(formatBytes(1, 'pt')).toBe('1 bytes')
    expect(formatBytes(999, 'pt')).toBe('999 bytes')
  })
})

describe('times and dates', () => {
  // A 24-hour clock in every language, as the JournalList and the date lines ask for it.
  it('hourCycle h23 gives 04:45 and 16:45 in every language of the program', () => {
    const d = new Date(2026, 10, 23, 16, 45)
    for (const lang of ['en', 'da', 'de', 'pl', 'nl', 'fr', 'es', 'it', 'pt', 'uk', 'sv', 'nb', 'el', 'zh']) {
      const s = new Intl.DateTimeFormat(lang, { hour: '2-digit', minute: '2-digit', hourCycle: 'h23' }).format(d)
      expect(s, lang).toMatch(/16.45/)
      expect(s, lang).not.toMatch(/PM|pm|μ\.μ|下午/)
    }
  })
})
