// Verifier finding G6: on the Done page there is never a frame with two main buttons while the try-it card
// is shown, not even the first one after the card appears (before effects run). The test watches every DOM
// insertion and attribute/class change synchronously, so a later effect that fixes the page does not hide it.
import { cleanup, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import type { JournalEntry } from '../api/types.ts'
import { fakeClient, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

afterEach(cleanup)

const cfg = (id: string): JournalEntry => ({
  id: `c-${id}`, time: '2026-11-21T10:00:00Z', kind: 'config_file', target: `/x/${id}`, text: 'test.engine.journal.token',
  params: { assistant_id: id, assistant: id, name: id }, undone: false,
})

describe('Done: one main button at every moment', () => {
  it('never two .btn.primary while a try-it card is in the document', async () => {
    const seen: string[] = []
    const check = () => {
      const primaries = document.querySelectorAll('.btn.primary')
      if (primaries.length > 1 && document.querySelector('article.try-card')) {
        seen.push(Array.from(primaries).map((b) => (b.textContent ?? '').trim()).join(' | '))
      }
    }
    const protoNode = Node.prototype as unknown as Record<string, (...a: unknown[]) => unknown>
    const origs = new Map<string, (...a: unknown[]) => unknown>()
    for (const name of ['appendChild', 'insertBefore', 'removeChild', 'replaceChild']) {
      const orig = protoNode[name]
      origs.set(name, orig)
      protoNode[name] = function (this: Node, ...a: unknown[]) {
        const r = orig.apply(this, a)
        check()
        return r
      }
    }
    const setAttr = Element.prototype.setAttribute
    Element.prototype.setAttribute = function (this: Element, k: string, v: string) {
      setAttr.call(this, k, v)
      check()
    }
    const cn = Object.getOwnPropertyDescriptor(Element.prototype, 'className')!
    Object.defineProperty(Element.prototype, 'className', {
      configurable: true,
      get: cn.get,
      set(this: Element, v: string) {
        cn.set!.call(this, v)
        check()
      },
    })
    try {
      const c = fakeClient(makeState('done'))
      c.getJournal.mockResolvedValue({ entries: [cfg('claude_code')] })
      await renderApp(c)
      await screen.findByRole('heading', { name: T('ui.try.heading') })
    } finally {
      for (const [name, orig] of origs) protoNode[name] = orig
      Element.prototype.setAttribute = setAttr
      Object.defineProperty(Element.prototype, 'className', cn)
    }
    expect(seen, `frames with two main buttons: ${JSON.stringify(seen)}`).toEqual([])
    // and settled: exactly one
    expect(document.querySelectorAll('.btn.primary').length).toBeLessThanOrEqual(1)
  })
})
