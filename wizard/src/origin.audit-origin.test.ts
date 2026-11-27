// Audit, Task 5b: the origin address is data in one place; no wizard source and no locale text holds it.
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import en from '../../catalog/locales/en/ui.json'
import promise from '../../catalog/locales/en/promise.json'

function files(dir: string, keep: (p: string) => boolean, out: string[] = []): string[] {
  for (const n of readdirSync(dir)) {
    const p = join(dir, n)
    if (statSync(p).isDirectory()) {
      if (n === 'node_modules' || n === 'test') continue
      files(p, keep, out)
    } else if (keep(p)) out.push(p)
  }
  return out
}

const isTest = (p: string) => /\.test\.|\.check\./.test(p)

describe('the origin address is not written in the wizard', () => {
  const src = files(join(__dirname), (p) => !isTest(p) && /\.(ts|tsx|json|css|html)$/.test(p))
  it('scans a real set of files', () => {
    expect(src.length).toBeGreaterThan(30)
  })
  it('no wizard source holds github.com/PlainHome or any other github.com address', () => {
    for (const p of src) {
      const text = readFileSync(p, 'utf8')
      expect(text.includes('github.com/PlainHome'), p).toBe(false)
      expect(/github\.com\//i.test(text), `${p} holds a github.com address`).toBe(false)
    }
  })
  it('no locale text, in any language, holds a github.com address', () => {
    const loc = join(__dirname, '..', '..', 'catalog', 'locales')
    const all = files(loc, (p) => p.endsWith('.json'))
    expect(all.length).toBeGreaterThan(5)
    for (const p of all) expect(/github\.com\//i.test(readFileSync(p, 'utf8')), p).toBe(false)
  })
})

describe('the English origin texts', () => {
  const texts = { ...en, ...promise } as Record<string, string>
  it('exist under the contract keys', () => {
    for (const k of ['ui.origin.link', 'ui.promise.origin.text', 'ui.promise.origin.click']) expect(texts[k]?.trim(), k).toBeTruthy()
  })
  it('are short and for a non-technical person', () => {
    expect(texts['ui.origin.link'].split(/\s+/).length).toBeLessThanOrEqual(6)
    const long = `${texts['ui.promise.origin.text']} ${texts['ui.promise.origin.click']}`
    expect(long.split(/\s+/).length).toBeLessThanOrEqual(45)
    expect(long + texts['ui.origin.link']).not.toMatch(/\b(repository|repo|URL|HTTP|API|commit)\b|:\/\//i)
  })
})
