// Plan 2026-12-02-install-ways, Task 6: the shared watch part, Watch({ way }) in steps/install/Watch.tsx,
// on the last page of each way. Driven through the whole app: the engine reports the saved place and the
// elapsed search time sits in sessionStorage under 'plainhome-ai-connector.install.elapsed' (the only key left).
import { act, cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { T, makeInstallView } from '../../test/fixture.ts'
import { renderApp } from '../../test/render.tsx'
import { engineAt, pageIndex, titleOf, way } from '../../test/installways.ts'

const POLL_MS = 10_000 // the poll interval of today's Install.tsx
const LONG_WAIT_MS = 30 * 60_000 // after this long the list of things to check is added
const ELAPSED = 'plainhome-ai-connector.install.elapsed'
type W = 'pi' | 'minipc' | 'vm'
const watchPage = (w: W) => pageIndex(w, 'watch')

beforeEach(() => {
  vi.useFakeTimers({ shouldAdvanceTime: true })
  sessionStorage.clear()
})
afterEach(() => {
  vi.useRealTimers()
  vi.restoreAllMocks()
})

async function watching(w: W, over: Parameters<typeof engineAt>[3] = {}, seed?: number) {
  if (seed !== undefined) sessionStorage.setItem(ELAPSED, String(seed))
  const c = engineAt(w, watchPage(w), 'windows', over)
  c.installWatch.mockResolvedValue(makeInstallView({ way: w, page: watchPage(w), ...over }))
  await renderApp(c)
  await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
  return c
}
const checkItems = () => {
  const head = screen.getByText(T('ui.install.check_heading'))
  return Array.from(head.parentElement!.querySelectorAll('li')).map((li) => li.textContent)
}

describe('the watch part, per way', () => {
  it('the data ends every way in a watch page', () => {
    for (const w of ['pi', 'minipc', 'vm'] as W[]) expect(way(w).pages.at(-1)!.id).toBe('watch')
  })

  it('mini PC check list starts with the stick', async () => {
    await watching('minipc', {}, LONG_WAIT_MS)
    const items = checkItems()
    expect(items[0]).toBe(T('ui.install.check.minipc.1'))
    expect(items).toHaveLength(4)
    for (const n of [2, 3, 4]) expect(screen.queryByText(T(`ui.install.check.${n}`))).toBeNull()
    for (const n of [2, 3, 4]) expect(screen.getByText(T(`ui.install.check.minipc.${n}`))).toBeTruthy()
  })

  it('the vm check list names the bridged network', async () => {
    await watching('vm', {}, LONG_WAIT_MS)
    expect(screen.getByText(T('ui.install.check.vm.1'))).toBeTruthy()
    expect(checkItems()[0]).toBe(T('ui.install.check.vm.1'))
    for (const n of [2, 3]) expect(screen.getByText(T(`ui.install.check.vm.${n}`))).toBeTruthy()
    expect(screen.queryByText(T('ui.install.check.2'))).toBeNull()
    expect(screen.queryByText(T('ui.install.check.minipc.1'))).toBeNull()
  })

  it('the Raspberry Pi check list is today\'s', async () => {
    await watching('pi', {}, LONG_WAIT_MS)
    expect(checkItems()).toEqual([1, 2, 3, 4].map((n) => T(`ui.install.check.${n}`)))
    expect(screen.queryByText(T('ui.install.check.minipc.1'))).toBeNull()
  })

  it('the check list is not shown before the long wait', async () => {
    await watching('minipc', {}, 60_000)
    expect(screen.queryByText(T('ui.install.check_heading'))).toBeNull()
  })

  it('the check list appears when the search has run long enough (the wait counts as before)', async () => {
    await watching('minipc', {}, LONG_WAIT_MS - 5_000)
    await act(() => vi.advanceTimersByTimeAsync(POLL_MS))
    expect(await screen.findByText(T('ui.install.check_heading'))).toBeTruthy()
    expect(checkItems()[0]).toBe(T('ui.install.check.minipc.1'))
  })

  it('type the address is offered on the mini PC and VM ways', async () => {
    for (const w of ['minipc', 'vm'] as W[]) {
      const c = await watching(w)
      const b = screen.getByRole('button', { name: T('ui.install.type_address') }) // at once, no long wait
      expect(b, w).toBeTruthy()
      fireEvent.click(b)
      await waitFor(() => expect(c.goto, w).toHaveBeenCalledWith('find'))
      cleanup()
    }
  })

  it('type the address is offered on the Raspberry Pi way too (the spec wins over the plan)', async () => {
    const c = await watching('pi')
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.type_address') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
  })

  it('type the address is not on the pages before the watch page', async () => {
    for (const [w, id] of [['minipc', 'disk'], ['vm', 'outline'], ['pi', 'start']] as [W, string][]) {
      await renderApp(engineAt(w, pageIndex(w, id)))
      await screen.findByRole('heading', { name: w === 'pi' ? T('ui.install.pi_heading') : titleOf(w, id) })
      expect(screen.queryByRole('button', { name: T('ui.install.type_address') }), `${w}/${id}`).toBeNull()
      cleanup()
    }
  })

  it('polling and use-this behave as before', async () => {
    const ready = [{ name: 'homeassistant', url: 'http://10.0.0.5', version: '2026.11.2', state: 'ready' as const }]
    for (const w of ['pi', 'minipc', 'vm'] as W[]) {
      const c = engineAt(w, watchPage(w))
      c.installWatch.mockResolvedValue(makeInstallView({ way: w, page: watchPage(w), found: ready }))
      await renderApp(c)
      await waitFor(() => expect(c.installWatch, w).toHaveBeenCalledTimes(1))
      await act(() => vi.advanceTimersByTimeAsync(POLL_MS - 500))
      expect(c.installWatch.mock.calls.length, `${w}: not before the interval`).toBe(1)
      await act(() => vi.advanceTimersByTimeAsync(500))
      await waitFor(() => expect(c.installWatch.mock.calls.length, `${w}: once per interval`).toBe(2))
      fireEvent.click(await screen.findByRole('button', { name: new RegExp(T('ui.install.use_this')) }))
      await waitFor(() => expect(c.findConnect, w).toHaveBeenCalledWith('http://10.0.0.5', true))
      await waitFor(() => expect(c.goto, w).toHaveBeenCalledWith('find'))
      cleanup()
    }
  })

  it('the search shows what it found, and the elapsed time, on every way', async () => {
    for (const w of ['pi', 'minipc', 'vm'] as W[]) {
      await watching(w)
      expect(screen.getByText(T('ui.install.searching'), { exact: false }), w).toBeTruthy()
      cleanup()
    }
  })
})

describe('a search still running when the way is changed (M-1)', () => {
  it('"Choose another way" from the watch page: the late answer does not write the old time back', async () => {
    let release!: () => void
    const late = new Promise<ReturnType<typeof makeInstallView>>((res) => {
      release = () => res(makeInstallView({ way: 'minipc', page: watchPage('minipc') }))
    })
    const c = engineAt('minipc', watchPage('minipc'))
    c.installWatch.mockReturnValue(late)
    await renderApp(c)
    await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
    await waitFor(() => expect(c.installWatch).toHaveBeenCalledTimes(1))
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.way.change') }))
    await screen.findByRole('heading', { name: T('ui.install.way.heading') })
    await act(async () => {
      release()
      await Promise.resolve()
      await vi.advanceTimersByTimeAsync(50)
    })
    expect(sessionStorage.getItem(ELAPSED)).toBeNull()
  })
})
