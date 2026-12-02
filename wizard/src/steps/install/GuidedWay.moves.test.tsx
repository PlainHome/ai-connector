// Plan 2026-12-02-install-ways, tasks 5 to 7, correction round 2 (review I-1 to I-4 and the rulings):
// a double click moves one page only, focus lands on the new page's heading, the system comes with the
// install view, a failed save does not leave a stale error, a saved page this system skips opens on the
// next shown page, and "I already have Home Assistant" from the middle of a way.
import { act, cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../../api/client.ts'
import { T, makeInstallView } from '../../test/fixture.ts'
import { renderApp } from '../../test/render.tsx'
import { LINKS_VIEW, engineAt, openPage, pageIndex, step, titleOf, way, type Sys } from '../../test/installways.ts'

const nextKey = (w: string, id: string) => `ui.install.${w}.${id}.next`
const settle = (ms = 80) => act(async () => void (await new Promise((r) => setTimeout(r, ms))))
/** Longer than any sensible "ignore a second click" moment, shorter than a test limit. */
const PAUSE = 1200
const nextBtn = () => document.querySelector<HTMLButtonElement>('button.next')!

beforeEach(() => sessionStorage.clear())
afterEach(() => vi.restoreAllMocks())

const headingNow = (name: string) => {
  const a = document.activeElement
  expect(a?.tagName, `focus is on ${a?.tagName} "${a?.textContent?.slice(0, 40)}", wanted the heading "${name}"`).toBe('H2')
  expect(a?.textContent ?? '').toContain(name)
}

describe('a double click moves one page only (I-1)', () => {
  it.each([
    ['need', 'download'],
    ['disk', 'restart'],
  ])('two immediate clicks on Next from %s show %s and save one place', async (from, to) => {
    const { c } = await openPage('minipc', from)
    fireEvent.click(nextBtn())
    fireEvent.click(nextBtn()) // the same place on the new page: what a double click presses
    expect(await screen.findByRole('heading', { name: titleOf('minipc', to) })).toBeTruthy()
    await settle(150)
    expect(screen.getByRole('heading', { name: titleOf('minipc', to) })).toBeTruthy()
    expect(c.installPlace).toHaveBeenCalledTimes(1)
    expect(c.installPlace).toHaveBeenCalledWith('minipc', pageIndex('minipc', to))
  })

  it('two immediate clicks on Back from the disk page show the page before and save one place', async () => {
    const { c } = await openPage('minipc', 'disk')
    const back = () => screen.getByRole('button', { name: T('ui.common.back') })
    fireEvent.click(back())
    fireEvent.click(screen.queryByRole('button', { name: T('ui.common.back') }) ?? back())
    const before = way('minipc').pages[pageIndex('minipc', 'disk') - 1].id
    expect(await screen.findByRole('heading', { name: titleOf('minipc', before) })).toBeTruthy()
    await settle(150)
    expect(screen.getByRole('heading', { name: titleOf('minipc', before) })).toBeTruthy()
    expect(c.installPlace).toHaveBeenCalledTimes(1)
  })

  it('the second click of a double click on Back from page 2 does not drop the way', async () => {
    const { c } = await openPage('minipc', 'download')
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.back') }))
    fireEvent.click(screen.queryByRole('button', { name: T('ui.common.back') }) ?? screen.getByRole('button', { name: T('ui.install.way.change') }))
    expect(await screen.findByRole('heading', { name: titleOf('minipc', 'need') })).toBeTruthy()
    await settle(150)
    expect(screen.queryByRole('heading', { name: T('ui.install.way.heading') })).toBeNull()
    expect(c.installPlace).toHaveBeenCalledTimes(1)
    expect(c.installPlace).toHaveBeenCalledWith('minipc', 0)
  })

  it('a click with detail 2 (the browser\'s second click of a double click) does not move a second page', async () => {
    const { c } = await openPage('minipc', 'need')
    fireEvent.click(nextBtn(), { detail: 1 })
    await screen.findByRole('heading', { name: titleOf('minipc', 'download') })
    fireEvent.click(nextBtn(), { detail: 2 })
    await settle(150)
    expect(screen.getByRole('heading', { name: titleOf('minipc', 'download') })).toBeTruthy()
    expect(c.installPlace).toHaveBeenCalledTimes(1)
  })

  it('a click after a short pause still moves (the guard is not a lock)', async () => {
    const { c } = await openPage('minipc', 'need')
    fireEvent.click(nextBtn())
    await screen.findByRole('heading', { name: titleOf('minipc', 'download') })
    await settle(PAUSE)
    fireEvent.click(nextBtn())
    expect(await screen.findByRole('heading', { name: titleOf('minipc', 'smartscreen') })).toBeTruthy()
    expect(c.installPlace).toHaveBeenCalledTimes(2)
  })
})

describe('focus is on the new page\'s heading after every move (I-2)', () => {
  it('after Next', async () => {
    await openPage('minipc', 'need')
    fireEvent.click(nextBtn())
    await screen.findByRole('heading', { name: titleOf('minipc', 'download') })
    await waitFor(() => headingNow(titleOf('minipc', 'download')))
  })

  it('after Back', async () => {
    await openPage('minipc', 'download')
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.back') }))
    await screen.findByRole('heading', { name: titleOf('minipc', 'need') })
    await waitFor(() => headingNow(titleOf('minipc', 'need')))
  })

  it('after "Choose another way": the chooser\'s heading', async () => {
    await openPage('minipc', 'disk')
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.way.change') }))
    await screen.findByRole('heading', { name: T('ui.install.way.heading') })
    await waitFor(() => headingNow(T('ui.install.way.heading')))
  })

  it.each(['minipc', 'vm'] as const)('after choosing the %s way: the first page\'s heading', async (w) => {
    await renderApp(engineAt('', 0))
    fireEvent.click(await screen.findByRole('button', { name: new RegExp(T(`ui.install.way.${w}.title`)) }))
    const first = way(w).pages[0].id
    await screen.findByRole('heading', { name: titleOf(w, first) })
    await waitFor(() => headingNow(titleOf(w, first)))
  })

  it('after Next to the watch page (the primary button is gone there)', async () => {
    const last = way('minipc').pages.length - 2
    const id = way('minipc').pages[last].id
    await openPage('minipc', id)
    fireEvent.click(nextBtn())
    await screen.findByRole('heading', { name: T('ui.install.watch_heading') })
    await waitFor(() => headingNow(T('ui.install.watch_heading')))
  })
})

describe('the system comes with the install view (I-3)', () => {
  it('a Mac reported by the install view skips the Windows page and shows no Windows picture', async () => {
    const { c } = await openPage('minipc', 'download', 'darwin')
    expect(c.getInstall).toHaveBeenCalled()
    fireEvent.click(nextBtn())
    const to = way('minipc').pages[step('minipc', pageIndex('minipc', 'download'), 1, 'darwin')].id
    expect(await screen.findByRole('heading', { name: titleOf('minipc', to) })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: titleOf('minipc', 'smartscreen') })).toBeNull()
  })

  it.each([['plan9'], ['']])('an unknown system (%j): every page with an untried mark shows no picture at all', async (sys) => {
    for (const p of way('minipc').pages) {
      if (!p.untried || p.untried.length === 0) continue
      const c = engineAt('minipc', pageIndex('minipc', p.id), 'windows', { system: sys })
      await renderApp(c)
      await screen.findByRole('heading', { name: titleOf('minipc', p.id) })
      await settle(60)
      expect(document.querySelectorAll('img').length, `${p.id} on "${sys}": no picture of a screen we have not seen`).toBe(0)
      expect(screen.queryByRole('img'), p.id).toBeNull()
      cleanup()
    }
  })

  it('an unknown system still shows the page and its primary button (the way does not break)', async () => {
    const c = engineAt('minipc', pageIndex('minipc', 'need'), 'windows', { system: '' })
    await renderApp(c)
    expect(await screen.findByRole('heading', { name: titleOf('minipc', 'need') })).toBeTruthy()
    expect(screen.getByRole('button', { name: T(nextKey('minipc', 'need')) })).toBeTruthy()
  })

  it('a failing privacy call changes nothing for the pages (it is not asked for the system)', async () => {
    const c = engineAt('minipc', pageIndex('minipc', 'smartscreen'), 'windows')
    c.getPromise.mockRejectedValue(new Error('down'))
    await renderApp(c)
    expect(await screen.findByRole('heading', { name: titleOf('minipc', 'smartscreen') })).toBeTruthy()
    await settle(60)
    expect(screen.getByRole('img', { name: T('ui.install.shot.win_smartscreen.alt') })).toBeTruthy()
  })
})

describe('a saved place the system skips opens on the next shown page', () => {
  it.each(['darwin', 'linux'] as Sys[])('smartscreen saved on Windows, opened on %s: the page after it', async (sys) => {
    const w = 'minipc'
    const c = engineAt(w, pageIndex(w, 'smartscreen'), sys)
    await renderApp(c)
    const to = way(w).pages[step(w, pageIndex(w, 'smartscreen'), 1, sys)].id
    expect(await screen.findByRole('heading', { name: titleOf(w, to) })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: titleOf(w, 'smartscreen') })).toBeNull()
    // Back from there goes to the page before the skipped one
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.back') }))
    const before = way(w).pages[step(w, pageIndex(w, to), -1, sys)].id
    expect(await screen.findByRole('heading', { name: titleOf(w, before) })).toBeTruthy()
    expect(before).not.toBe('smartscreen')
  })

  it('a page number out of range opens on a page of the way, not a blank', async () => {
    await renderApp(engineAt('minipc', 999))
    const last = way('minipc').pages.at(-1)!.id
    expect(await screen.findByRole('heading', { name: titleOf('minipc', last) })).toBeTruthy()
  })
})

describe('a failed save and the error box (I-4)', () => {
  /** A save the test settles by hand. */
  function deferred() {
    let resolve!: () => void
    let reject!: (e: unknown) => void
    const p = new Promise<ReturnType<typeof makeInstallView>>((res, rej) => {
      resolve = () => res(makeInstallView())
      reject = rej
    })
    return { p, resolve, reject }
  }
  const boom = new ApiError(500, 'test.engine.error.unreachable')

  it('a save fails, a later save succeeds: no error box', async () => {
    const c = engineAt('minipc', pageIndex('minipc', 'need'))
    await renderApp(c)
    await screen.findByRole('heading', { name: titleOf('minipc', 'need') })
    const a = deferred()
    c.installPlace.mockImplementationOnce(() => a.p)
    fireEvent.click(nextBtn()) // save A (pending)
    await screen.findByRole('heading', { name: titleOf('minipc', 'download') })
    await settle(PAUSE)
    fireEvent.click(nextBtn()) // save B (default: succeeds)
    await screen.findByRole('heading', { name: titleOf('minipc', 'smartscreen') })
    await act(async () => {
      a.reject(boom)
      await new Promise((r) => setTimeout(r, 100))
    })
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledTimes(2))
    await settle(100)
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('the latest save failed: the box shows, and "Try again" saves the place now on screen', async () => {
    const c = engineAt('minipc', pageIndex('minipc', 'need'))
    await renderApp(c)
    await screen.findByRole('heading', { name: titleOf('minipc', 'need') })
    c.installPlace.mockRejectedValueOnce(boom)
    fireEvent.click(nextBtn())
    await screen.findByRole('heading', { name: titleOf('minipc', 'download') })
    expect(await screen.findByRole('alert')).toBeTruthy()
    // the person goes on; the box stays for the save that failed
    await settle(PAUSE)
    c.installPlace.mockRejectedValueOnce(boom)
    fireEvent.click(nextBtn())
    await screen.findByRole('heading', { name: titleOf('minipc', 'smartscreen') })
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledTimes(2))
    expect(await screen.findByRole('alert')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.retry') }))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledTimes(3))
    expect(c.installPlace).toHaveBeenLastCalledWith('minipc', pageIndex('minipc', 'smartscreen'))
    await waitFor(() => expect(screen.queryByRole('alert')).toBeNull())
  })
})

describe('"I already have Home Assistant" from the middle of a way', () => {
  const places: Array<['pi' | 'minipc' | 'vm', string]> = [
    ['pi', 'written'],
    ['minipc', 'disk'],
    ['vm', 'outline'],
  ]
  it.each(places)('%s: goes to Find and forgets the place, as it did before the ways existed', async (w, id) => {
    const page = w === 'pi' ? 2 : pageIndex(w, id)
    const c = engineAt(w, page)
    await renderApp(c)
    await screen.findByRole('button', { name: T('ui.install.have_one') })
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.have_one') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
    // The place is reset, so coming back to the install step opens the chooser, not the old page.
    await waitFor(() => expect(c.installPlace).toHaveBeenLastCalledWith('', 0))
    expect(c.goto).toHaveBeenCalledTimes(1)
    expect(LINKS_VIEW.installer_download).toBeTruthy()
  })
})
