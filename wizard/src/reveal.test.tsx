import { act, cleanup, render, screen } from '@testing-library/react'
import { useState } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { isTyping, useReveal } from './reveal.ts'

function Probe({ already = false }: { already?: boolean }) {
  const [shown, setShown] = useState(already)
  const ref = useReveal<HTMLDivElement>(shown)
  return (
    <div>
      <button onClick={() => setShown(true)}>{'go'}</button>
      {shown && <div ref={ref}>{'result'}</div>}
    </div>
  )
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
  delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
})

describe('reveal', () => {
  it('brings the result into view, smoothly', async () => {
    const spy = vi.fn()
    Element.prototype.scrollIntoView = spy
    window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as never
    render(<Probe />)
    expect(spy).not.toHaveBeenCalled()
    await act(async () => screen.getByText('go').click())
    expect(spy).toHaveBeenCalledWith({ block: 'nearest', behavior: 'smooth' })
  })
  it('does not scroll when the page opens with the work already done', async () => {
    const spy = vi.fn()
    Element.prototype.scrollIntoView = spy
    window.matchMedia = vi.fn().mockReturnValue({ matches: false }) as never
    render(<Probe already />)
    await act(async () => undefined)
    expect(spy).not.toHaveBeenCalled()
  })
  it('does not animate when the person asked for less motion', async () => {
    const spy = vi.fn()
    Element.prototype.scrollIntoView = spy
    window.matchMedia = vi.fn().mockReturnValue({ matches: true }) as never
    render(<Probe />)
    await act(async () => screen.getByText('go').click())
    expect(spy).toHaveBeenCalledWith({ block: 'nearest', behavior: 'auto' })
  })
  it('knows when the person is typing', () => {
    render(<input aria-label="a" />)
    expect(isTyping()).toBe(false)
    screen.getByLabelText('a').focus()
    expect(isTyping()).toBe(true)
  })
})
