// Independent tests for audit LOW-03: the focus trap must not stop on hidden controls.
import { describe, expect, it } from 'vitest'
import { focusables } from './promise.ts'

const make = (html: string) => {
  const root = document.createElement('div')
  root.innerHTML = html
  document.body.appendChild(root)
  return root
}
const ids = (r: HTMLElement) => focusables(r).map((e) => e.id)

describe('audit LOW-03: focusables', () => {
  it('keeps ordinary controls and the summary of a folded block', () => {
    const r = make('<button id="a">a</button><details><summary id="s">s</summary><button id="in">x</button></details><a id="l" href="/x">l</a>')
    expect(ids(r)).toContain('a')
    expect(ids(r)).toContain('s')
    expect(ids(r)).toContain('l')
    r.remove()
  })
  it('drops a control inside a closed fold, keeps it once open', () => {
    const r = make('<details id="d"><summary id="s">s</summary><button id="in">x</button></details>')
    expect(ids(r)).not.toContain('in')
    r.querySelector('details')!.setAttribute('open', '')
    expect(ids(r)).toContain('in')
    r.remove()
  })
  it('drops a control with a hidden ancestor, not only one that is hidden itself', () => {
    const r = make('<div hidden><button id="h">h</button></div><button id="v" hidden>v</button><section hidden><div><input id="deep"></div></section><button id="ok">ok</button>')
    expect(ids(r)).toEqual(['ok'])
    r.remove()
  })
  it('keeps the order of the controls that stay', () => {
    const r = make('<button id="1"></button><div hidden><button id="2"></button></div><input id="3"><button id="4" disabled></button><button id="5"></button>')
    expect(ids(r)).toEqual(['1', '3', '5'])
    r.remove()
  })
})
