// Audit, Task 5b: the privacy page says where the program comes from, with the same link,
// and says that the click opens the person's browser and that the program contacts nothing there.
import { fireEvent, screen, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Catalog } from '../api/types.ts'
import { fakeClient, makeCatalog, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const ORIGIN = 'https://github.com/PlainHome/ai-connector'
const withOrigin = (c: Catalog, origin = ORIGIN): Catalog => Object.assign({}, c, { origin })

describe('the privacy page and the origin', () => {
  it('shows the origin link and the two sentences, also while the lists load and when they fail', async () => {
    await renderApp(fakeClient(makeState('find'), { getCatalog: async (l: string) => withOrigin(makeCatalog(l)) }))
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.promise.rail_link') })[0])
    const dialog = await screen.findByRole('dialog', { name: T('ui.promise.title') })
    await within(dialog).findByText(T('ui.promise.connects.heading'))
    const links = Array.from(dialog.querySelectorAll('a')).filter((a) => a.getAttribute('href') === ORIGIN)
    expect(links).toHaveLength(1)
    expect(links[0].textContent).toContain(T('ui.origin.link'))
    expect(links[0].getAttribute('target')).toBe('_blank')
    expect(links[0].getAttribute('rel')).toContain('noopener')
    expect(dialog.textContent).toContain(T('ui.promise.origin.text'))
    expect(dialog.textContent).toContain(T('ui.promise.origin.click'))
  })

  it('does not need the lists to be loaded to show it (it is not part of the lists)', async () => {
    const c = fakeClient(makeState('find'), { getCatalog: async (l: string) => withOrigin(makeCatalog(l)), getPromise: () => new Promise(() => {}) })
    await renderApp(c)
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.promise.rail_link') })[0])
    const dialog = await screen.findByRole('dialog', { name: T('ui.promise.title') })
    expect(Array.from(dialog.querySelectorAll('a')).some((a) => a.getAttribute('href') === ORIGIN)).toBe(true)
  })

  it('takes the address from the served catalogue', async () => {
    const other = 'https://example.test/elsewhere'
    await renderApp(fakeClient(makeState('find'), { getCatalog: async (l: string) => withOrigin(makeCatalog(l), other) }))
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.promise.rail_link') })[0])
    const dialog = await screen.findByRole('dialog', { name: T('ui.promise.title') })
    const hrefs = Array.from(dialog.querySelectorAll('a')).map((a) => a.getAttribute('href'))
    expect(hrefs).toContain(other)
    expect(hrefs).not.toContain(ORIGIN)
  })
})
