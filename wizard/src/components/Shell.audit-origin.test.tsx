// Audit, Task 5b: the rail's foot and the narrow-screen footer show where the program comes from.
// Contract: Catalog.origin (from /api/catalog) holds the address; the label is the text ui.origin.link.
import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Catalog, StepId } from '../api/types.ts'
import { fakeClient, makeCatalog, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const ORIGIN = 'https://github.com/PlainHome/ai-connector'
// Object.assign keeps this compiling before Catalog has the field.
const withOrigin = (c: Catalog, origin = ORIGIN): Catalog => Object.assign({}, c, { origin })
const client = (step: StepId) => fakeClient(makeState(step), { getCatalog: async (l: string) => withOrigin(makeCatalog(l)) })
const originLinks = (scope: ParentNode) => Array.from(scope.querySelectorAll('a')).filter((a) => a.getAttribute('href') === ORIGIN)

describe('the origin link in the rail and the narrow footer', () => {
  it('is in the rail foot (in the part that scrolls, never only in the pinned pickers) and in the narrow footer, on every page', async () => {
    for (const step of ['welcome', 'install', 'find', 'access', 'done'] as StepId[]) {
      const { unmount } = await renderApp(client(step))
      const note = document.querySelector('.side-note') as HTMLElement
      const foot = document.querySelector('.narrow-foot') as HTMLElement
      for (const [name, box] of [['rail foot', note], ['narrow footer', foot]] as const) {
        const links = originLinks(box)
        expect(links, `${name} on ${step}`).toHaveLength(1)
        expect(links[0].textContent, name).toContain(T('ui.origin.link'))
        expect(box.querySelector('.side-version'), `${name} has the version`).not.toBeNull()
        // the link sits with the version, in the same box
        expect(links[0].closest('.side-note, .narrow-foot')).toBe(box)
      }
      expect(note.closest('.side-scroll'), step).not.toBeNull()
      expect(originLinks(document.querySelector('.side-pickers') as HTMLElement)).toHaveLength(0)
      unmount()
    }
  })

  it('goes through the shared outside-link component: a new tab in the browser, never the window itself', async () => {
    await renderApp(client('find'))
    const before = window.location.href
    for (const a of [...originLinks(document.querySelector('.side-note') as HTMLElement), ...originLinks(document.querySelector('.narrow-foot') as HTMLElement)]) {
      expect(a.getAttribute('target')).toBe('_blank')
      expect(a.getAttribute('rel')).toContain('noopener')
      expect(a.textContent).toContain(T('ui.common.opens_new_tab'))
      fireEvent.click(a)
    }
    expect(window.location.href).toBe(before)
  })

  it('takes its text from the catalogue: a changed text shows, nothing is hard-coded', async () => {
    const c = fakeClient(makeState('find'), { getCatalog: async (l: string) => withOrigin(makeCatalog(l, { 'ui.origin.link': 'Zebra origin label' })) })
    await renderApp(c)
    expect((document.querySelector('.side-note') as HTMLElement).textContent).toContain('Zebra origin label')
    expect((document.querySelector('.narrow-foot') as HTMLElement).textContent).toContain('Zebra origin label')
  })

  it('takes its address from the catalogue the program serves, not from the component', async () => {
    const other = 'https://example.test/elsewhere'
    await renderApp(fakeClient(makeState('find'), { getCatalog: async (l: string) => withOrigin(makeCatalog(l), other) }))
    expect(originLinks(document.body)).toHaveLength(0)
    const hrefs = Array.from((document.querySelector('.side-note') as HTMLElement).querySelectorAll('a')).map((a) => a.getAttribute('href'))
    expect(hrefs).toContain(other)
  })

  it('stays out of the main column, so the word budget of the pages is untouched', async () => {
    await renderApp(client('find'))
    expect(originLinks(document.getElementById('main') as HTMLElement)).toHaveLength(0)
    expect(screen.getByRole('main').textContent).not.toContain(T('ui.origin.link'))
  })
})
