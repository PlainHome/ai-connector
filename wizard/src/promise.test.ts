import { describe, expect, it } from 'vitest'
import { focusables } from './promise.ts'

const html = (s: string) => {
  const root = document.createElement('div')
  root.innerHTML = s
  document.body.append(root)
  return root
}

describe('focusables', () => {
  it('leaves out controls inside a hidden ancestor, not only the hidden node itself', () => {
    const root = html('<button id="a">a</button><div hidden><button id="b">b</button></div>')
    expect(focusables(root).map((e) => e.id)).toEqual(['a'])
  })
  it('leaves out controls inside a closed fold but keeps its summary; an open fold counts', () => {
    const root = html('<details><summary id="s1">s</summary><button id="b1">b</button></details><details open><summary id="s2">s</summary><button id="b2">b</button></details>')
    expect(focusables(root).map((e) => e.id)).toEqual(['s1', 's2', 'b2'])
  })
  it('a fold inside a closed fold stays out, even when it is open itself', () => {
    const root = html('<details><summary id="s">s</summary><details open><summary id="n">n</summary><button id="b">b</button></details></details>')
    expect(focusables(root).map((e) => e.id)).toEqual(['s'])
  })
})
