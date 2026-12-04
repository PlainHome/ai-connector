// Final review, minor 2: two rows that are both "new" and "ready" must not give two main buttons
// (DESIGN.md: one main button per page). Only the first such row gets `btn primary`.
import { cleanup, screen } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { T, makeInstallView } from '../../test/fixture.ts'
import { renderApp } from '../../test/render.tsx'
import { engineAt, pageIndex } from '../../test/installways.ts'

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  sessionStorage.clear()
})
afterEach(() => {
  cleanup()
  vi.useRealTimers()
  vi.restoreAllMocks()
})

const A = { name: 'Home-2', url: 'http://192.0.2.20:8123', version: '2026.12.0', state: 'ready', mark: 'new' }
const B = { name: 'Home-3', url: 'http://192.0.2.21:8123', version: '2026.12.0', state: 'ready', mark: 'new' }

describe('two new and ready rows', () => {
  it('show exactly one main button', async () => {
    const w = 'minipc'
    const c = engineAt(w, pageIndex(w, 'watch'))
    c.installWatch.mockResolvedValue(makeInstallView({ way: w, page: pageIndex(w, 'watch'), found: [A, B] } as never))
    await renderApp(c)
    await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
    await screen.findAllByText(A.name)
    const main = document.querySelectorAll('#main button.btn.primary')
    expect(main).toHaveLength(1)
    // both rows can still be chosen
    expect(screen.getAllByRole('button', { name: new RegExp(T('ui.install.use_this')) })).toHaveLength(2)
  })
})
