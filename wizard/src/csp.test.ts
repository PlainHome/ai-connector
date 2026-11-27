import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

// The server sends "Content-Security-Policy: default-src 'self'; ..." with no style-src, so the
// browser refuses an inline <style> element (also one a script inserts) and a style="" attribute
// that is written as markup. React's `style={{...}}` prop is set through the CSSOM and is allowed.
// jsdom does not enforce the policy, so the wizard's source is checked instead.
function walk(dir: string, out: string[] = []): string[] {
  for (const n of readdirSync(dir)) {
    const p = join(dir, n)
    if (statSync(p).isDirectory()) walk(p, out)
    else out.push(p)
  }
  return out
}

describe('nothing in the wizard needs an inline style the server\'s policy blocks', () => {
  const src = walk(join(__dirname)).filter((f) => /\.(tsx?|html)$/.test(f) && !f.includes('.test.'))
  const html = readFileSync(join(__dirname, '..', 'index.html'), 'utf8')
  it('has no <style> element in any source file', () => {
    expect(src.filter((f) => /<style[\s>]/.test(readFileSync(f, 'utf8')))).toEqual([])
    expect(html).not.toMatch(/<style[\s>]/)
  })
  it('writes no style="" attribute as a string, and creates no style sheet from script (innerHTML, insertAdjacentHTML, cssText, a style element, CSSStyleSheet)', () => {
    const bad = src.filter((f) => /style=["'`]|innerHTML|insertAdjacentHTML|dangerouslySetInnerHTML|\.cssText|setAttribute\(\s*['"]style|createElement\(\s*['"]style|CSSStyleSheet|adoptedStyleSheets/.test(readFileSync(f, 'utf8')))
    expect(bad).toEqual([])
    expect(html).not.toMatch(/\sstyle=/)
  })
  it('the server policy has no style-src that would change this', () => {
    const go = readFileSync(join(__dirname, '..', '..', 'internal', 'server', 'server.go'), 'utf8')
    expect(go).toMatch(/const csp = "default-src 'self'/)
    expect(go.match(/const csp = "[^"]*"/)![0]).not.toMatch(/style-src|unsafe-inline/)
  })
})
