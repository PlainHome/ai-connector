import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

// A board is a picture with fixed colours. A class name the boards use must not also have a rule in
// the wizard's own style sheets, or that rule would reach into the picture.
const boards = __dirname
// The picture files; the dialog, the opener and the copy line are the wizard's own and use its classes.
const picture = (n: string) => n.endsWith('.tsx') && !['BoardCopy.tsx', 'BoardDialog.tsx', 'BoardOpener.tsx'].includes(n)
const styles = join(__dirname, '..', '..', 'styles')

function classesUsed(): Set<string> {
  const out = new Set<string>()
  for (const f of readdirSync(boards).filter(picture)) {
    const src = readFileSync(join(boards, f), 'utf8')
    for (const m of src.matchAll(/(?:className|cls)=(?:"([^"]*)"|\{`([^`]*)`\})/g)) for (const c of (m[1] ?? m[2]).split(/\s+/)) if (c && !c.startsWith('$')) out.add(c)
    for (const m of src.matchAll(/'((?:bd-[\w-]+ ?)+)'/g)) for (const c of m[1].split(' ')) out.add(c)
  }
  // the classes the style sheet of the boards itself names
  const sheet = readFileSync(join(boards, 'boards.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')
  for (const m of sheet.matchAll(/\.([A-Za-z][\w-]*)/g)) out.add(m[1])
  return out
}

describe('the boards are shielded from the wizard\'s style sheets', () => {
  it('no class used inside components/boards/ has a rule in styles/*.css', () => {
    const used = classesUsed()
    expect(used.size).toBeGreaterThan(40)
    const wizardCss = readdirSync(styles).filter((n) => n.endsWith('.css')).map((n) => readFileSync(join(styles, n), 'utf8')).join('\n')
    const ruled = new Set([...wizardCss.matchAll(/\.([A-Za-z_][\w-]*)/g)].map((m) => m[1]))
    expect([...used].filter((c) => ruled.has(c))).toEqual([])
  })

  it('a board depends on no theme colour token', () => {
    for (const f of readdirSync(boards).filter(picture)) {
      const src = readFileSync(join(boards, f), 'utf8')
      expect(src.match(/var\(--(?!font-body)[a-z-]+/g)?.filter((v) => !/^var\(--(b|t|t2|f|m|warm|hot|cool|ok|on|onf|l|a|w)$/.test(v)) ?? []).toEqual([])
    }
  })
})
