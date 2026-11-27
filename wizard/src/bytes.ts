// A byte count for the person, in SI units (1 kB = 1000 bytes) and the page's
// language. The unit names come from Intl, not from this program's texts.
const UNITS = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'] as const

export function formatBytes(n: number, lang: string): string {
  let v = Math.max(0, n)
  let i = 0
  while (v >= 1000 && i < UNITS.length - 1) {
    v /= 1000
    i++
  }
  try {
    return new Intl.NumberFormat(lang, { style: 'unit', unit: UNITS[i], unitDisplay: 'short', maximumFractionDigits: i === 0 ? 0 : 1 }).format(v)
  } catch {
    return `${v.toFixed(i === 0 ? 0 : 1)} ${['B', 'kB', 'MB', 'GB', 'TB'][i]}`
  }
}
