// Beta.2 task 5, design 5.18: after an install the new Home Assistant is listed first and marked, the one that
// was already there is marked and asks before it is used. The engine sends `mark` on each found instance
// ('new', 'old' or ''). Texts come from the locale through T(); the keys under ui.install.watch.* are new.
// "The main button" is the button with the classes `btn primary` (the wizard's one main-button style).
import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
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

const NEW = { name: 'Home-2', url: 'http://192.0.2.20:8123', version: '2026.12.0', state: 'ready', mark: 'new' }
const OLD = { name: 'Home', url: 'http://192.0.2.10:8123', version: '2026.11.2', state: 'ready', mark: 'old' }

async function watching(found: unknown[]) {
  const w = 'minipc'
  const c = engineAt(w, pageIndex(w, 'watch'))
  c.installWatch.mockResolvedValue(makeInstallView({ way: w, page: pageIndex(w, 'watch'), found } as never))
  await renderApp(c)
  await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
  await screen.findAllByText(found[0] ? (found[0] as { name: string }).name : '')
  return c
}
const rows = () => Array.from(document.querySelectorAll<HTMLElement>('#main li.choice'))
const rowOf = (name: string) => rows().find((r) => r.querySelector('.choice-title')?.textContent === name)!

describe('the new Home Assistant first', () => {
  it('lists the new one first, even when the old one is sent first', async () => {
    await watching([OLD, NEW])
    expect(rows().map((r) => r.querySelector('.choice-title')!.textContent)).toEqual(['Home-2', 'Home'])
    expect(within(rows()[0]).getByText(T('ui.install.watch.mark_new'))).toBeTruthy()
    expect(within(rows()[1]).getByText(T('ui.install.watch.mark_old'))).toBeTruthy()
    expect(within(rows()[0]).queryByText(T('ui.install.watch.mark_old'))).toBeNull()
    expect(within(rows()[1]).queryByText(T('ui.install.watch.mark_new'))).toBeNull()
  })

  it('every row shows its address and version', async () => {
    await watching([OLD, NEW])
    for (const i of [NEW, OLD]) {
      const txt = rowOf(i.name).textContent!
      expect(txt).toContain(T('ui.find.instance_detail', { address: i.url, version: i.version }))
    }
  })

  it('the only main button belongs to the new row', async () => {
    await watching([OLD, NEW])
    const main = document.querySelectorAll('#main button.btn.primary')
    expect(main).toHaveLength(1)
    expect(rowOf('Home-2').contains(main[0])).toBe(true)
    expect(rowOf('Home').querySelector('button.primary')).toBeNull()
    // the old row still has a button to choose it
    expect(within(rowOf('Home')).getByRole('button', { name: new RegExp(T('ui.install.use_this')) })).toBeTruthy()
  })

  it('the new one connects at once, without a question', async () => {
    const c = await watching([OLD, NEW])
    fireEvent.click(within(rowOf('Home-2')).getByRole('button', { name: new RegExp(T('ui.install.use_this')) }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith(NEW.url, true))
    expect(screen.queryByText(T('ui.install.watch.ask_old'))).toBeNull()
  })

  it('the old one asks first; No connects nothing', async () => {
    const c = await watching([OLD, NEW])
    fireEvent.click(within(rowOf('Home')).getByRole('button', { name: new RegExp(T('ui.install.use_this')) }))
    expect(await screen.findByText(T('ui.install.watch.ask_old'))).toBeTruthy()
    expect(c.findConnect).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.watch.ask_no') }))
    await waitFor(() => expect(screen.queryByText(T('ui.install.watch.ask_old'))).toBeNull())
    await act(() => vi.advanceTimersByTimeAsync(50))
    expect(c.findConnect).not.toHaveBeenCalled()
    expect(c.goto).not.toHaveBeenCalledWith('find')
  })

  it('the old one asks first; Yes connects to it', async () => {
    const c = await watching([OLD, NEW])
    fireEvent.click(within(rowOf('Home')).getByRole('button', { name: new RegExp(T('ui.install.use_this')) }))
    await screen.findByText(T('ui.install.watch.ask_old'))
    expect(c.findConnect).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.watch.ask_yes') }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith(OLD.url, true))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
  })

  it('with no new row, a plain row keeps today\'s main button and no mark', async () => {
    const plain = { name: 'Home', url: 'http://192.0.2.10:8123', version: '2026.11.2', state: 'ready', mark: '' }
    const c = await watching([plain])
    expect(screen.queryByText(T('ui.install.watch.mark_new'))).toBeNull()
    expect(screen.queryByText(T('ui.install.watch.mark_old'))).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: new RegExp(T('ui.install.use_this')) }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith(plain.url, true))
    expect(screen.queryByText(T('ui.install.watch.ask_old'))).toBeNull()
  })

  it('the question is a named group and focus moves to No', async () => {
    await watching([OLD, NEW])
    fireEvent.click(within(rowOf('Home')).getByRole('button', { name: new RegExp(T('ui.install.use_this')) }))
    const q = await screen.findByText(T('ui.install.watch.ask_old'))
    const group = q.closest('[role="group"]') as HTMLElement
    expect(group).toBeTruthy()
    const label = document.getElementById(group.getAttribute('aria-labelledby') ?? '')
    expect(label?.textContent).toBe('Home')
    expect(rowOf('Home').contains(label)).toBe(true)
    await waitFor(() => expect(document.activeElement).toBe(screen.getByRole('button', { name: T('ui.install.watch.ask_no') })))
  })
})
