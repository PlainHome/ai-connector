// Independent tests for audit MED-10: no empty bar above the page on wide windows.
import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const css = readFileSync(join(__dirname, 'layout.css'), 'utf8')

/** Splits the sheet into top-level blocks: plain rules and @media blocks with their inner rules. */
function parse(src: string) {
  const s = src.replace(/\/\*[\s\S]*?\*\//g, '')
  const out: { media: string | null; sel: string; body: string }[] = []
  const walk = (text: string, media: string | null) => {
    let i = 0
    while (i < text.length) {
      const open = text.indexOf('{', i)
      if (open < 0) break
      const head = text.slice(i, open).trim()
      let depth = 1
      let j = open + 1
      while (j < text.length && depth > 0) {
        if (text[j] === '{') depth++
        else if (text[j] === '}') depth--
        j++
      }
      const inner = text.slice(open + 1, j - 1)
      if (head.startsWith('@media')) walk(inner, head)
      else for (const sel of head.split(',')) out.push({ media, sel: sel.trim(), body: inner })
      i = j
    }
  }
  walk(s, null)
  return out
}
const rules = parse(css)
const decl = (r: { body: string }, prop: string) => new RegExp(`(?:^|[;\\s])${prop}\\s*:\\s*([^;]+)`).exec(r.body)?.[1].trim()
const narrow = (m: string | null) => !!m && /max-width:\s*56rem/.test(m)

/** The display the bar ends up with: later rules win; the narrow query counts only when narrow. Default of a header is block. */
const effective = (isNarrow: boolean) => {
  let d = 'block'
  for (const r of rules) {
    if (r.sel !== '.topbar') continue
    if (r.media && !(isNarrow && narrow(r.media))) continue
    d = decl(r, 'display') ?? d
  }
  return d
}
const minHeightWide = () => {
  let h: string | undefined
  for (const r of rules) if (r.sel === '.topbar' && !r.media) h = decl(r, 'min-block-size') ?? h
  return h
}

describe('audit MED-10: the top bar', () => {
  it('on a wide window the bar takes no height: it is not displayed (or has no minimum height)', () => {
    const d = effective(false)
    expect(d === 'none' || !minHeightWide()).toBe(true)
  })
  it('the narrow layout still shows the bar as a box', () => {
    expect(['flex', 'block', 'grid']).toContain(effective(true))
  })
  it('the narrow bar still holds the brand and the pickers', () => {
    expect(rules.some((r) => narrow(r.media) && r.sel === '.topbar-brand' && decl(r, 'display') === 'block')).toBe(true)
    expect(rules.some((r) => narrow(r.media) && r.sel === '.topbar-pickers' && decl(r, 'display') === 'flex')).toBe(true)
  })
  it('the wide layout hides the narrow-only parts (which is why the bar would be empty)', () => {
    expect(rules.some((r) => !r.media && r.sel === '.topbar-pickers' && decl(r, 'display') === 'none')).toBe(true)
    expect(rules.some((r) => !r.media && r.sel === '.topbar-brand' && decl(r, 'display') === 'none')).toBe(true)
  })
})
