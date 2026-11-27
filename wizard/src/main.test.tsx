import { screen, waitFor } from '@testing-library/react'
import { expect, it, vi } from 'vitest'
import { makeCatalog, makeState, T } from './test/fixture.ts'

it('mounts the app into #root', async () => {
  vi.stubGlobal('fetch', async (path: string) => {
    const body = path.startsWith('/api/catalog') ? makeCatalog() : makeState('welcome')
    return new Response(JSON.stringify(body), { status: 200 })
  })
  vi.stubGlobal('EventSource', class { addEventListener() {} close() {} })
  const root = document.createElement('div')
  root.id = 'root'
  document.body.appendChild(root)
  await import('./main.tsx')
  await waitFor(() => {
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(T('welcome.heading'))
  })
  root.remove()
  vi.unstubAllGlobals()
})
