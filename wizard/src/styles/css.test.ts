import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const components = readFileSync(join(__dirname, 'components.css'), 'utf8')
const rule = (sel: string) => components.split('\n').find((l) => l.startsWith(`${sel} {`)) ?? ''

describe('style rules that jsdom cannot show', () => {
  it('a link button is left-aligned when its text wraps (a <button> centres by default)', () => {
    expect(rule('.link-button')).toMatch(/text-align:\s*start/)
  })
  it('the colour switch label is shown in the rail too', () => {
    expect(components).not.toMatch(/\.side-pickers \.theme-label\s*\{\s*display:\s*none/)
  })
  it('the top bar takes no room where the rail is shown (wide windows), and is a flex row where it is folded away', () => {
    const layout = readFileSync(join(__dirname, 'layout.css'), 'utf8')
    const media = layout.indexOf('@media (max-width: 56rem)', layout.indexOf('.topbar {'))
    expect(media).toBeGreaterThan(0)
    const wide = layout.slice(0, media)
    const narrow = layout.slice(media)
    expect(wide).toMatch(/\.topbar \{[^}]*display:\s*none/)
    expect(wide).not.toMatch(/\.topbar \{[^}]*display:\s*flex/)
    expect(narrow).toMatch(/\.topbar \{[^}]*display:\s*flex/)
  })
})
