// Beta.2 task 8: the wizard follows the site's design guide (DESIGN.md). Token names and values are the
// site's tokens.css, copied here as literals (the site is another repository; this test never reads it).
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'

const srcDir = join(__dirname, '..')
const tokens = readFileSync(join(__dirname, 'tokens.css'), 'utf8').replace(/\/\*[\s\S]*?\*\//g, '')

const LIGHT: Record<string, string> = {
  '--paper': '#f3f5f9', '--side': '#e8ecf3', '--surface': '#ffffff', '--ink': '#131a2a', '--ink-2': '#56617a',
  '--line': '#d5dbe6', '--line-strong': '#78839c', '--accent': '#2456e6', '--accent-hover': '#1b45c0',
  '--on-accent': '#ffffff', '--accent-soft': '#e4ebff', '--ok': '#18794e', '--ok-soft': '#dff2e8',
  '--info-soft': '#e1e9f5', '--focus': '#2456e6',
  '--font-body': "system-ui, -apple-system, 'Segoe UI', Roboto, 'Noto Sans', 'Helvetica Neue', Arial, sans-serif",
  '--font-head': "Seravek, 'Gill Sans Nova', Ubuntu, Calibri, 'DejaVu Sans', source-sans-pro, sans-serif",
  '--font-code': "ui-monospace, 'Cascadia Mono', 'SF Mono', Menlo, Consolas, monospace",
  '--step--1': '0.875rem', '--step-0': '1.0625rem', '--step-1': '1.25rem',
  '--step-2': 'clamp(1.75rem, 1.25rem + 2vw, 2.5rem)',
  '--space-1': '0.25rem', '--space-2': '0.5rem', '--space-3': '0.75rem', '--space-4': '1rem',
  '--space-5': '1.5rem', '--space-6': '2rem', '--space-7': '3rem',
  '--radius-s': '6px', '--radius-m': '10px', '--measure': '40rem',
}
const DARK: Record<string, string> = {
  '--paper': '#0f1420', '--side': '#0b0f18', '--surface': '#171e2e', '--ink': '#e9eefb', '--ink-2': '#93a0bd',
  '--line': '#27314a', '--line-strong': '#5b6a8c', '--accent': '#7aa2ff', '--accent-hover': '#9bb8ff',
  '--on-accent': '#081226', '--accent-soft': '#1b2744', '--ok': '#58d6a0', '--ok-soft': '#12301f',
  '--info-soft': '#18263c', '--focus': '#9bb8ff',
}

/** The declarations of the first block whose head matches `head` (after the optional media wrapper). */
function block(src: string, head: RegExp): Record<string, string> {
  const m = head.exec(src)
  if (!m) return {}
  const start = src.indexOf('{', m.index) + 1
  const end = src.indexOf('}', start)
  const out: Record<string, string> = {}
  for (const d of src.slice(start, end).split(';')) {
    const i = d.indexOf(':')
    if (i > 0 && d.trim().startsWith('--')) out[d.slice(0, i).trim()] = d.slice(i + 1).trim()
  }
  return out
}
const light = block(tokens, /:root\s*\{/)
const systemDark = block(tokens, /:root:not\(\[data-theme="light"\]\)\s*\{/)
const forcedDark = block(tokens, /:root\[data-theme="dark"\]\s*\{/)

function files(dir: string): string[] {
  return readdirSync(dir, { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? files(join(dir, e.name)) : /\.(css|tsx?|json)$/.test(e.name) && e.name !== 'tokens.design.test.ts' ? [join(dir, e.name)] : [])
}

describe('tokens as in DESIGN.md', () => {
  it('the name --teal is gone from every file under wizard/src (definition and use)', () => {
    const hits = files(srcDir).filter((f) => /--(on-)?teal/.test(readFileSync(f, 'utf8')))
    expect(hits).toEqual([])
  })
  for (const [name, value] of Object.entries(LIGHT)) {
    it(`light ${name} is the site's value`, () => expect(light[name]).toBe(value))
  }
  for (const [name, value] of Object.entries(DARK)) {
    it(`dark (system) ${name} is the site's value`, () => expect(systemDark[name]).toBe(value))
    it(`dark (chosen) ${name} is the site's value`, () => expect(forcedDark[name]).toBe(value))
  }
})
