import { describe, expect, it } from 'vitest'
import type { Catalog } from './api/types.ts'
import { STEP_IDS } from './api/types.ts'
import { neighbour } from './context.ts'

const catalog: Catalog = { lang: 'en', languages: [], steps: STEP_IDS.map((id) => ({ id, title: `step.${id}.title` })), texts: {}, version: '', origin: '', shell: 'browser', ideas: [], install_ways: [] }

describe('neighbour and the optional install step', () => {
  it('Welcome and Find skip it: the default path is Welcome, Find', () => {
    expect(neighbour(catalog, 'welcome', 1)).toBe('find')
    expect(neighbour(catalog, 'find', -1)).toBe('welcome')
  })
  it('on the install step itself, back is Welcome and next is Find', () => {
    expect(neighbour(catalog, 'install', -1)).toBe('welcome')
    expect(neighbour(catalog, 'install', 1)).toBe('find')
  })
  it('other steps are unchanged', () => {
    expect(neighbour(catalog, 'find', 1)).toBe('signin')
    expect(neighbour(catalog, 'done', 1)).toBeNull()
  })
})
