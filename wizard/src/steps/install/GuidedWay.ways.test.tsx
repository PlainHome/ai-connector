// Plan 2026-12-02-install-ways, Task 5 (the guided pages), with the controller's rulings. The router is
// steps/Install.tsx; the pages are GuidedWay({ way, page, links }) in steps/install/GuidedWay.tsx and the
// page in WayPage.tsx. Everything is driven through the whole app: the engine (a fake client) reports a
// saved place (getInstall -> way, page, links), the wizard opens exactly there, and every move is saved
// through client.installPlace(way, page). The system comes from getPromise(lang).system (see test/installways.ts).
import { cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { T } from '../../test/fixture.ts'
import { renderApp, openFolds } from '../../test/render.tsx'
import {
  LINKS_VIEW, SHOT_DATA, SYSTEMS, engineAt, isVisible, mainText, openPage, pageIndex, shownOn, step, titleOf, visibleText, way, type Sys,
} from '../../test/installways.ts'

const NO_PLACEHOLDER = /\{[A-Za-z0-9_]+\}/
const GUIDED = ['minipc', 'vm'] as const
const nextKey = (w: string, id: string) => `ui.install.${w}.${id}.next`
const differentKey = (w: string, id: string) => (id === 'watch' ? 'ui.install.watch.different' : `ui.install.${w}.${id}.different`)

beforeEach(() => sessionStorage.clear())
afterEach(() => vi.restoreAllMocks())

describe('guided ways: where the person is', () => {
  it('opens on the saved page after a restart', async () => {
    await openPage('minipc', 'disk')
    expect(screen.queryByRole('heading', { name: T('ui.install.way.heading') })).toBeNull()
    expect(screen.getByText(T('ui.install.minipc.disk.two_disks'))).toBeTruthy()
  })

  it('opens on the saved page of every page of the mini PC way and the virtual machine way', async () => {
    for (const w of GUIDED) {
      for (const p of way(w).pages) {
        if (!shownOn(p, 'windows')) continue
        await openPage(w, p.id)
        expect(screen.queryByRole('heading', { name: T('ui.install.way.heading') }), `${w}/${p.id}`).toBeNull()
        cleanup()
      }
    }
  })

  it('with no saved way the chooser shows, not a page', async () => {
    const c = engineAt('', 0)
    await renderApp(c)
    expect(await screen.findByRole('heading', { name: T('ui.install.way.heading') })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: T('ui.install.minipc.need.title') })).toBeNull()
  })
})

describe('guided ways: nobody is left half way', () => {
  describe.each(GUIDED)('%s: the "Looks different?" way', (w) => {
    it.each(['windows', 'darwin', 'linux'] as Sys[])('every page has it on, on %s', async (sys) => {
      for (const p of way(w).pages) {
        if (!shownOn(p, sys)) continue
        const where = `${sys} ${w}/${p.id}`
        await openPage(w, p.id, sys)
        // a fold whose button says "Looks different?", shut at first, with a body when opened
        const fold = screen.getByRole('button', { name: new RegExp(T('ui.install.different').replace(/[?]/g, '\\?')) })
        expect(fold.getAttribute('aria-expanded'), where).toBe('false')
        fireEvent.click(fold)
        expect(fold.getAttribute('aria-expanded'), where).toBe('true')
        const body = document.getElementById(fold.getAttribute('aria-controls') ?? '')
        expect(body?.textContent?.trim().length ?? 0, `${where}: the fold is empty`).toBeGreaterThan(20)
        expect(screen.getByText(T(differentKey(w, p.id))), where).toBeTruthy()
        // Back: the first page goes back to the chooser, any other to the page before
        if (pageIndex(w, p.id) === 0) {
          expect(screen.getByRole('button', { name: T('ui.install.way.change') }), where).toBeTruthy()
        } else {
          expect(screen.getByRole('button', { name: T('ui.common.back') }), where).toBeTruthy()
          expect(screen.getByRole('button', { name: T('ui.install.way.change') }), `${where}: choose another way`).toBeTruthy()
        }
        expect(document.body.textContent, where).not.toMatch(NO_PLACEHOLDER)
        cleanup()
      }
    })
  })

  it('every guided page has Back and "Choose another way", and exactly one Back (no second one from the frame)', async () => {
    for (const w of GUIDED) {
      for (const p of way(w).pages) {
        if (!shownOn(p, 'windows')) continue
        await openPage(w, p.id)
        const backs = screen.queryAllByRole('button', { name: T('ui.common.back') })
        expect(backs.length, `${w}/${p.id}`).toBe(pageIndex(w, p.id) === 0 ? 0 : 1)
        expect(screen.getAllByRole('button', { name: T('ui.install.way.change') }).length, `${w}/${p.id}`).toBe(1)
        cleanup()
      }
    }
  })

  it('I already have Home Assistant is on every guided page and goes to Find', async () => {
    for (const w of GUIDED) {
      for (const p of way(w).pages) {
        if (!shownOn(p, 'windows')) continue
        const { c } = await openPage(w, p.id)
        fireEvent.click(screen.getByRole('button', { name: T('ui.install.have_one') }))
        await waitFor(() => expect(c.goto, `${w}/${p.id}`).toHaveBeenCalledWith('find'))
        cleanup()
      }
    }
  })

  describe.each(SYSTEMS)('on %s', (sys) => {
    describe.each(GUIDED)('%s', (w) => {
      it('every page before watch has exactly one primary button; it moves on to the next page and saves the place', async () => {
        for (const p of way(w).pages) {
          if (!shownOn(p, sys) || p.id === 'watch') continue
          const where = `${sys} ${w}/${p.id}`
          const { c } = await openPage(w, p.id, sys)
          const primaries = Array.from(document.querySelectorAll('button.next'))
          expect(primaries.length, where).toBe(1)
          expect(primaries[0].textContent, where).toContain(T(nextKey(w, p.id)))
          expect(screen.getByRole('button', { name: T(nextKey(w, p.id)) }), where).toBe(primaries[0])
          fireEvent.click(primaries[0])
          const to = step(w, pageIndex(w, p.id), 1, sys)
          await waitFor(() => expect(c.installPlace, where).toHaveBeenCalledWith(w, to))
          // and the page that follows is the one on screen
          const toId = way(w).pages[to].id
          expect(await screen.findByRole('heading', { name: titleOf(w, toId) }), where).toBeTruthy()
          cleanup()
        }
      })

      it('Back goes to the page before, and from the first page to the chooser; both are saved and shown', async () => {
        for (const p of way(w).pages) {
          if (!shownOn(p, sys)) continue
          const where = `${sys} ${w}/${p.id}`
          const i = pageIndex(w, p.id)
          const { c } = await openPage(w, p.id, sys)
          if (i === 0) {
            fireEvent.click(screen.getByRole('button', { name: T('ui.install.way.change') }))
            await waitFor(() => expect(c.installPlace, where).toHaveBeenCalledWith('', 0))
            expect(await screen.findByRole('heading', { name: T('ui.install.way.heading') }), where).toBeTruthy()
          } else {
            fireEvent.click(screen.getByRole('button', { name: T('ui.common.back') }))
            const to = step(w, i, -1, sys)
            await waitFor(() => expect(c.installPlace, where).toHaveBeenCalledWith(w, to))
            expect(await screen.findByRole('heading', { name: titleOf(w, way(w).pages[to].id) }), where).toBeTruthy()
          }
          cleanup()
        }
      })
    })
  })

  it('"Choose another way" is reachable from a page in the middle and shows the chooser', async () => {
    const { c } = await openPage('minipc', 'disk')
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.way.change') }))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('', 0))
    expect(await screen.findByRole('heading', { name: T('ui.install.way.heading') })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: T('ui.install.minipc.disk.title') })).toBeNull()
  })

  it('moving forward through the pages shows each page in turn', async () => {
    const { c } = await openPage('minipc', 'need')
    fireEvent.click(screen.getByRole('button', { name: T(nextKey('minipc', 'need')) }))
    expect(await screen.findByRole('heading', { name: T('ui.install.minipc.download.title') })).toBeTruthy()
    expect(c.installPlace).toHaveBeenLastCalledWith('minipc', 1)
    fireEvent.click(screen.getByRole('button', { name: T(nextKey('minipc', 'download')) }))
    expect(await screen.findByRole('heading', { name: T('ui.install.minipc.smartscreen.title') })).toBeTruthy()
  })
})

describe('guided ways: pictures, the Mac, Linux', () => {
  it('a Windows page with a picture shows the credit', async () => {
    await openPage('minipc', 'smartscreen', 'windows')
    expect(screen.getByRole('img', { name: T('ui.install.shot.win_smartscreen.alt') })).toBeTruthy()
    expect(screen.getByText(T('ui.install.shot.credit.windows'))).toBeTruthy()
    expect(screen.queryByText(T('ui.install.shot.credit.hai'))).toBeNull()
    expect(screen.queryByText(T('ui.install.untried.darwin'))).toBeNull()
  })

  it('on Windows every page with a shot shows that picture, its credit line and that the pictures are in English', async () => {
    for (const p of way('minipc').pages.filter((x) => x.shot)) {
      await openPage('minipc', p.id, 'windows')
      const shot = SHOT_DATA.find((s) => s.id === p.shot)!
      expect(screen.getByRole('img', { name: T(`ui.install.shot.${p.shot}.alt`) }), p.id).toBeTruthy()
      expect(document.querySelectorAll('img').length, p.id).toBe(1)
      if (shot.credit === 'hai' || shot.credit === 'windows') {
        expect(visibleText(T(`ui.install.shot.credit.${shot.credit}`)), `${p.id}: credit`).toBe(true)
        if (shot.credit === 'hai') expect(visibleText(T('ui.install.shot.english_only')), `${p.id}: English only`).toBe(true)
      }
      cleanup()
    }
  })

  it('a page without a shot has no picture, the boot page on every system', async () => {
    for (const sys of SYSTEMS) {
      await openPage('minipc', 'boot', sys)
      expect(screen.queryByRole('img'), sys).toBeNull()
      expect(document.querySelectorAll('img').length, sys).toBe(0)
      cleanup()
    }
  })

  it('a Mac sees the way, with the untried line and no picture', async () => {
    const c = engineAt('', 0, 'darwin')
    await renderApp(c)
    expect(await screen.findByRole('heading', { name: T('ui.install.way.heading') })).toBeTruthy()
    expect(screen.getByRole('button', { name: new RegExp(T('ui.install.way.minipc.title')) })).toBeTruthy()
    cleanup()
    for (const p of way('minipc').pages.filter((x) => x.untried?.includes('darwin'))) {
      await openPage('minipc', p.id, 'darwin')
      const line = await screen.findByText(T('ui.install.untried.darwin'))
      expect(isVisible(line), `${p.id}: the line is in a closed fold`).toBe(true)
      expect(screen.queryByRole('img'), `${p.id}: picture on a Mac`).toBeNull()
      expect(document.querySelectorAll('img').length, p.id).toBe(0)
      expect(mainText(), p.id).not.toMatch(/Windows PC/i) // no "use a Windows PC" detour
      cleanup()
    }
  })

  it('on a Mac the pages seen on the mini PC itself keep their picture', async () => {
    for (const id of ['disk', 'restart']) {
      await openPage('minipc', id, 'darwin')
      expect(screen.getByRole('img', { name: T(`ui.install.shot.${way('minipc').pages[pageIndex('minipc', id)].shot}.alt`) }), id).toBeTruthy()
      expect(screen.queryByText(T('ui.install.untried.darwin')), id).toBeNull()
      cleanup()
    }
  })

  it('Linux says "not yet tried from Linux" on the untried pages, with no picture, and skips the Windows page', async () => {
    for (const p of way('minipc').pages.filter((x) => x.untried?.includes('linux'))) {
      await openPage('minipc', p.id, 'linux')
      const line = await screen.findByText(T('ui.install.untried.linux'))
      expect(isVisible(line), p.id).toBe(true)
      expect(document.querySelectorAll('img').length, p.id).toBe(0)
      expect(screen.queryByText(T('ui.install.untried.darwin')), p.id).toBeNull()
      cleanup()
    }
  })

  it('smartscreen is skipped on a Mac and on Linux: Next from download goes past it, Back from setup too', async () => {
    for (const sys of ['darwin', 'linux'] as Sys[]) {
      const { c } = await openPage('minipc', 'download', sys)
      fireEvent.click(screen.getByRole('button', { name: T(nextKey('minipc', 'download')) }))
      await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('minipc', pageIndex('minipc', 'setup')))
      expect(c.installPlace).not.toHaveBeenCalledWith('minipc', pageIndex('minipc', 'smartscreen'))
      cleanup()
      const d = await openPage('minipc', 'setup', sys)
      fireEvent.click(screen.getByRole('button', { name: T('ui.common.back') }))
      await waitFor(() => expect(d.c.installPlace).toHaveBeenCalledWith('minipc', pageIndex('minipc', 'download')))
      cleanup()
    }
  })

  it('on Windows the smartscreen page is on the way', async () => {
    const { c } = await openPage('minipc', 'download', 'windows')
    fireEvent.click(screen.getByRole('button', { name: T(nextKey('minipc', 'download')) }))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('minipc', pageIndex('minipc', 'smartscreen')))
  })
})

describe('guided ways: the links come from the engine', () => {
  it('the download page names the releases page', async () => {
    await openPage('minipc', 'download')
    const [before] = T('ui.install.minipc.download.releases', { releases: LINKS_VIEW.installer_releases }).split(LINKS_VIEW.installer_releases)
    expect(mainText()).toContain(before.trim())
    expect(mainText()).toContain(LINKS_VIEW.installer_releases)
  })

  it('the download button opens the engine\'s address for this system, in a new tab', async () => {
    await openPage('minipc', 'download')
    const a = document.querySelector<HTMLAnchorElement>(`#main a[href="${LINKS_VIEW.installer_download}"]`)
    expect(a, 'no link to links.installer_download').not.toBeNull()
    expect(a!.target).toBe('_blank')
    expect(a!.rel).toContain('noopener')
    expect(a!.textContent!.trim().length).toBeGreaterThan(0)
    expect(a!.classList.contains('next')).toBe(false) // the link is not the primary button
  })

  it('the download and guide buttons open the engine links', async () => {
    const wanted: [string, string, string][] = [
      ['minipc', 'download', LINKS_VIEW.installer_download],
      ['minipc', 'secureboot', LINKS_VIEW.secure_boot_guide],
      ['vm', 'outline', LINKS_VIEW.ha_install_guide],
    ]
    for (const [w, id, href] of wanted) {
      await openPage(w as 'minipc' | 'vm', id)
      const a = document.querySelector<HTMLAnchorElement>(`#main a[href="${href}"]`)
      expect(a, `${w}/${id}: no link to ${href}`).not.toBeNull()
      expect(a!.target, `${w}/${id}`).toBe('_blank')
      expect(a!.rel, `${w}/${id}`).toContain('noopener')
      cleanup()
    }
  })

  it('the download link is also there on a Mac (the untried line does not remove it)', async () => {
    await openPage('minipc', 'download', 'darwin')
    expect(document.querySelector(`#main a[href="${LINKS_VIEW.installer_download}"]`)).not.toBeNull()
  })

  it('no page links to an address of its own: every link on a guided page is one the engine sent', async () => {
    const sent = new Set(Object.values(LINKS_VIEW))
    for (const w of GUIDED) {
      for (const p of way(w).pages) {
        if (!shownOn(p, 'windows')) continue
        await openPage(w, p.id)
        openFolds()
        for (const a of document.querySelectorAll<HTMLAnchorElement>('#main a[href]')) {
          expect(sent.has(a.getAttribute('href')!), `${w}/${p.id}: ${a.href}`).toBe(true)
        }
        cleanup()
      }
    }
  })
})

describe('guided ways: the seven ways a novice gets stuck', () => {
  it('need page says this computer must not be the mini PC', async () => {
    await openPage('minipc', 'need')
    const el = screen.getByText(T('ui.install.minipc.need.not_this_pc'))
    expect(el.closest('details:not([open])')).toBeNull()
    expect(isVisible(el)).toBe(true)
  })

  it('admin page says the window may be behind, visible', async () => {
    await openPage('minipc', 'admin')
    const el = screen.getByText(T('ui.install.minipc.admin.behind'))
    expect(el.closest('details:not([open])')).toBeNull()
    expect(isVisible(el)).toBe(true)
  })

  it('disk page warns about two disks, visible', async () => {
    await openPage('minipc', 'disk')
    const el = screen.getByText(T('ui.install.minipc.disk.two_disks'))
    expect(el.closest('details:not([open])')).toBeNull()
    expect(isVisible(el)).toBe(true)
  })

  it('stick out comes before Restart', async () => {
    await openPage('minipc', 'restart')
    const out = screen.getByText(T('ui.install.minipc.restart.stick_out'))
    const body = screen.getByText(T('ui.install.minipc.restart.body'))
    expect(isVisible(out)).toBe(true)
    expect(isVisible(body)).toBe(true)
    expect(out.compareDocumentPosition(body) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('the pages\' own sentences that matter are shown in the page, not inside a fold, on every system', async () => {
    const must: [string, string][] = [
      ['need', 'ui.install.minipc.need.not_this_pc'],
      ['admin', 'ui.install.minipc.admin.behind'],
      ['disk', 'ui.install.minipc.disk.two_disks'],
      ['restart', 'ui.install.minipc.restart.stick_out'],
    ]
    for (const sys of SYSTEMS) {
      for (const [id, key] of must) {
        if (sys === 'darwin' && key === 'ui.install.minipc.admin.behind') continue // a Windows sentence (taskbar)
        await openPage('minipc', id, sys)
        expect(visibleText(T(key)), `${sys} ${id}`).toBe(true)
        cleanup()
      }
    }
  })

  it('the download page says what the installer does on the network, once its details are open', async () => {
    await openPage('minipc', 'download')
    openFolds()
    expect(screen.getByText(T('ui.install.minipc.download.probes'))).toBeTruthy()
  })

  it('the welcome of the vm way: the page has its own title, body and next', async () => {
    await openPage('vm', 'outline')
    expect(screen.getByText(T('ui.install.vm.outline.body'))).toBeTruthy()
    expect(within(document.getElementById('main')!).getByRole('button', { name: T('ui.install.vm.outline.next') })).toBeTruthy()
  })

  it('the page text of every guided page before watch is on the page', async () => {
    for (const w of GUIDED) {
      for (const p of way(w).pages) {
        if (!shownOn(p, 'windows') || p.id === 'watch') continue
        await openPage(w, p.id)
        expect(screen.getByRole('heading', { name: titleOf(w, p.id) })).toBeTruthy()
        const firstSentence = T(`ui.install.${w}.${p.id}.body`).split(/(?<=[.!?])\s/)[0].replace(/\s+/g, ' ')
        expect(mainText(), `${w}/${p.id} body`).toContain(firstSentence)
        cleanup()
      }
    }
  })
})

describe('the Raspberry Pi way keeps its part in the engine, not the browser', () => {
  it('the Pi way keeps its part in the engine, not the browser', async () => {
    const c = engineAt('pi', 0)
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('pi', 1))
    expect(sessionStorage.getItem('plainhome-ai-connector.install.part')).toBeNull()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written_already') }))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('pi', 2))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.pi_on') }))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('pi', 3))
    await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
    expect(sessionStorage.getItem('plainhome-ai-connector.install.part')).toBeNull()
  })

  it('opening the Imager and saying the card is written saves page 2', async () => {
    const c = engineAt('pi', 1)
    c.installOpen.mockResolvedValue({ ...(await c.getInstall()), imager: { installed: true, running: true, download_url: '', page_url: '' } })
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written') }))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('pi', 2))
  })

  it('the saved Pi part is where the wizard opens', async () => {
    for (const [page, key] of [[0, 'ui.install.need.1'], [2, 'ui.install.pi.2']] as [number, string][]) {
      await renderApp(engineAt('pi', page))
      expect(await screen.findByText(T(key)), `page ${page}`).toBeTruthy()
      cleanup()
    }
    await renderApp(engineAt('pi', 3))
    expect(await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })).toBeTruthy()
  })

  it('"Choose another way" is reachable on every Pi part and clears the place', async () => {
    for (const page of [0, 1, 2, 3]) {
      const c = engineAt('pi', page)
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.way.change') }))
      await waitFor(() => expect(c.installPlace, `page ${page}`).toHaveBeenCalledWith('', 0))
      expect(await screen.findByRole('heading', { name: T('ui.install.way.heading') }), `page ${page}`).toBeTruthy()
      cleanup()
    }
  })
})
