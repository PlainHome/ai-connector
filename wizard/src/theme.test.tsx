import { fireEvent, render, screen } from '@testing-library/react'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import { applyTheme } from './theme.ts'
import ThemeSwitch from './components/ThemeSwitch.tsx'
import { I18nContext, makeI18n } from './i18n.ts'
import { WizardContext, type Wizard } from './context.ts'
import { makeCatalog, makeState } from './test/fixture.ts'
import ui from '../../catalog/locales/en/ui.json'

describe('applyTheme', () => {
  it('puts light and dark on the root element, and nothing for system', () => {
    const root = document.createElement('html')
    applyTheme('dark', root)
    expect(root.getAttribute('data-theme')).toBe('dark')
    applyTheme('light', root)
    expect(root.getAttribute('data-theme')).toBe('light')
    applyTheme('system', root)
    expect(root.hasAttribute('data-theme')).toBe(false)
    applyTheme('dark', root)
    applyTheme(undefined, root)
    expect(root.hasAttribute('data-theme')).toBe(false)
  })
})

describe('ThemeSwitch', () => {
  it('shows the chosen theme and asks the engine for another', () => {
    const calls: string[] = []
    const w = {
      state: makeState('find', { theme: 'light' }),
      catalog: makeCatalog(),
      changeTheme: async (t: string) => void calls.push(t),
    } as unknown as Wizard
    render(
      <I18nContext.Provider value={makeI18n(ui as Record<string, string>, 'en')}>
        <WizardContext.Provider value={w}>
          <ThemeSwitch />
        </WizardContext.Provider>
      </I18nContext.Provider>,
    )
    expect(screen.getByRole('button', { name: 'Light' }).getAttribute('aria-pressed')).toBe('true')
    expect(screen.getByRole('button', { name: 'Dark' }).getAttribute('aria-pressed')).toBe('false')
    fireEvent.click(screen.getByRole('button', { name: 'Dark' }))
    fireEvent.click(screen.getByRole('button', { name: 'Light' }))
    expect(calls).toEqual(['dark'])
  })
})

function walk(dir: string, out: string[] = []): string[] {
  for (const n of readdirSync(dir)) {
    const p = join(dir, n)
    if (statSync(p).isDirectory()) walk(p, out)
    else out.push(p)
  }
  return out
}

describe('colours live in tokens.css only', () => {
  const hex = /#[0-9a-fA-F]{3,8}\b/
  const slash = (p: string) => p.replaceAll('\\', '/')
  const files = walk(join(__dirname)).filter((f) => !f.includes('.test.')).map(slash)
  it('no #rrggbb in other css, nor in tsx outside the example boards', () => {
    const bad = files
      .filter((f) => (f.endsWith('.css') && !f.endsWith('tokens.css') && !f.includes('/boards/')) || (f.endsWith('.tsx') && !f.includes('/boards/')))
      .filter((f) => hex.test(readFileSync(f, 'utf8')))
    expect(bad).toEqual([])
  })
})

describe('the dark palette', () => {
  const css = readFileSync(join(__dirname, 'styles/tokens.css'), 'utf8')
  const vars = (block: string) => Object.fromEntries([...block.matchAll(/(--[a-z0-9-]+):\s*([^;]+);/g)].map((m) => [m[1], m[2].trim()]))
  it('is the same for "system is dark" and for "chosen dark" (two copies in tokens.css)', () => {
    const media = css.match(/@media \(prefers-color-scheme: dark\) \{\s*:root:not\(\[data-theme="light"\]\) \{([^}]*)\}/)
    const chosen = css.match(/:root\[data-theme="dark"\] \{([^}]*)\}/)
    expect(media && chosen).toBeTruthy()
    const a = vars(media![1])
    expect(Object.keys(a).length).toBeGreaterThan(15)
    expect(a).toEqual(vars(chosen![1]))
  })
})
