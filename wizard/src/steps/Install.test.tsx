import { act, fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { InstallView } from '../api/types.ts'
import { fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const imager = (over: Partial<InstallView['imager']> = {}): InstallView['imager'] => ({ installed: true, running: false, download_url: 'https://dl.test/imager.exe', page_url: 'https://pi.test/software', ...over })
const noLinks = { installer_download: '', installer_releases: '', secure_boot_guide: '', ha_install_guide: '' }
const view = (over: Partial<InstallView['imager']> = {}, found: InstallView['found'] = []): InstallView => ({ imager: imager(over), found, way: 'pi', page: 0, system: 'windows', links: noLinks })
const at = (page: number): InstallView => ({ ...view(), page })
const btn = (key: string) => screen.getByRole('button', { name: T(key) })

function setup(v: InstallView = view()) {
  const c = fakeClient(makeState('install'))
  c.getInstall.mockResolvedValue(v)
  c.installOpen.mockResolvedValue({ ...v, imager: { ...v.imager, running: true } })
  return c
}
async function toPart4(c: ReturnType<typeof setup>) {
  await renderApp(c)
  fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
  fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
  fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written') }))
  fireEvent.click(btn('ui.install.pi_on'))
  await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
}

describe('Install page', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    sessionStorage.clear()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('part 1 says what is needed and that the card is erased; the later parts are not open yet', async () => {
    await renderApp(setup())
    for (const n of [1, 2, 3, 4]) expect(screen.getByText(T(`ui.install.need.${n}`))).toBeTruthy()
    expect(screen.getByText(T('ui.install.erase_warning'))).toBeTruthy()
    expect(screen.queryByRole('heading', { level: 2, name: T('ui.install.imager_heading') })).toBeNull()
    expect(screen.queryByRole('button', { name: T('ui.common.next') })).toBeNull()
  })

  it('"I have all of this" only opens part 2: no call to the engine, and reopening the page starts at part 1 again', async () => {
    const c = setup()
    const first = await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    await screen.findByRole('heading', { level: 2, name: T('ui.install.imager_heading') })
    expect(c.goto).not.toHaveBeenCalled()
    expect(c.findConnect).not.toHaveBeenCalled()
    expect(c.installOpen).not.toHaveBeenCalled()
    first.unmount() // the page is left, by whatever way
    expect(sessionStorage.getItem('plainhome-ai-connector.install.part')).toBeNull()
    await renderApp(setup())
    expect(await screen.findByRole('button', { name: T('ui.install.have_all') })).toBeTruthy()
  })

  it('Imager missing: download button opens in a new tab, the page link is small, check again reads again', async () => {
    const c = setup(view({ installed: false }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    const dl = (await screen.findByRole('link', { name: new RegExp(T('ui.install.download')) })) as HTMLAnchorElement
    expect(dl.href).toBe('https://dl.test/imager.exe')
    expect(dl.target).toBe('_blank')
    expect(dl.rel).toContain('noopener')
    expect(screen.getByRole('link', { name: new RegExp(T('ui.install.other_systems')) })).toBeTruthy()
    expect(screen.queryByRole('button', { name: T('ui.install.open') })).toBeNull()
    c.getInstall.mockResolvedValue(view())
    fireEvent.click(btn('ui.install.installed_check'))
    expect(await screen.findByRole('button', { name: T('ui.install.open') })).toBeTruthy()
  })

  it('an empty download url shows only the page link', async () => {
    await renderApp(setup(view({ installed: false, download_url: '' })))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    await screen.findByRole('link', { name: new RegExp(T('ui.install.other_systems')) })
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.install.download')) })).toBeNull()
  })

  it('Imager running: asks to close it first and offers no Open button', async () => {
    await renderApp(setup(view({ running: true })))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    expect(await screen.findByText(T('ui.install.imager_running'))).toBeTruthy()
    expect(screen.queryByRole('button', { name: T('ui.install.open') })).toBeNull()
  })

  it('opening shows the four lines and the notes; the written button moves on to part 3', async () => {
    const c = setup()
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
    for (const n of [1, 2, 3, 4]) expect(await screen.findByText(T(`ui.install.step.${n}`))).toBeTruthy()
    expect(screen.queryByText(T('ui.install.permission_note'))).toBeNull()
    openFolds()
    expect(screen.getByText(T('ui.install.permission_note'))).toBeTruthy()
    expect(screen.getByText(T('ui.install.window_note'))).toBeTruthy()
    expect(c.installOpen).toHaveBeenCalledTimes(1)
    fireEvent.click(btn('ui.install.written'))
    expect(await screen.findByText(T('ui.install.pi.2'))).toBeTruthy()
  })

  it.each([
    ['engine.imager_declined', 'You said no to the question'],
    ['engine.imager_running', 'Imager is open, close it'],
    ['engine.imager_list_failed', 'List could not be fetched'],
    ['engine.imager_list_empty', 'List is empty'],
    ['engine.imager_start_failed', 'Imager could not be started'],
  ])('open error %s is shown in place and the button stays usable', async (key, text) => {
    const c = setup()
    c.installOpen.mockRejectedValue(new ApiError(409, key))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
    expect(await screen.findByText(text)).toBeTruthy()
    expect((screen.getByRole('button', { name: T('ui.install.open') }) as HTMLButtonElement).disabled).toBe(false)
  })

  it('open answering imager_missing shows the download part again', async () => {
    const c = setup()
    c.installOpen.mockRejectedValue(new ApiError(409, 'engine.imager_missing'))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
    expect(await screen.findByText('Imager not found')).toBeTruthy()
    expect(screen.getByRole('link', { name: new RegExp(T('ui.install.download')) })).toBeTruthy()
  })

  it('part 4 polls every 10 seconds, one call at a time, shows the time and the states, and stops when left', async () => {
    const c = setup()
    let release: (v: InstallView) => void = () => {}
    c.installWatch.mockResolvedValueOnce(view())
    await toPart4(c)
    await waitFor(() => expect(c.installWatch).toHaveBeenCalledTimes(1))
    expect(screen.getByText(new RegExp(T('ui.install.elapsed_under')))).toBeTruthy()
    c.installWatch.mockReturnValueOnce(new Promise((r) => (release = r)))
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    expect(c.installWatch).toHaveBeenCalledTimes(2)
    // The second call is still open: nothing overlaps.
    await act(() => vi.advanceTimersByTimeAsync(30_000))
    expect(c.installWatch).toHaveBeenCalledTimes(2)
    await act(async () => release(view({}, [{ name: 'homeassistant', url: 'http://10.0.0.5', version: '', state: 'preparing' }])))
    expect(await screen.findByText(T('ui.install.state.preparing'))).toBeTruthy()
    expect(screen.getByText(T('ui.install.slow_short'))).toBeTruthy()
    openFolds()
    expect(screen.getByText(T('ui.install.slow_first_start'))).toBeTruthy()
    c.installWatch.mockResolvedValue(view({}, [{ name: 'homeassistant', url: 'http://10.0.0.5', version: '2026.11.2', state: 'onboarding' }]))
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    expect(await screen.findByText(T('ui.install.state.onboarding'))).toBeTruthy()
    const link = screen.getByRole('link', { name: new RegExp(T('ui.install.account_link')) }) as HTMLAnchorElement
    expect(link.href).toBe('http://10.0.0.5/')
    expect(screen.getByText(T('ui.install.account_soon'))).toBeTruthy()
    expect(screen.queryByRole('button', { name: new RegExp(T('ui.install.use_this')) })).toBeNull()
    // Leaving the page stops the poll.
    fireEvent.click(btn('ui.install.have_one'))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
    const calls = c.installWatch.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(60_000))
    expect(c.installWatch.mock.calls.length).toBe(calls)
  })

  it('a hidden tab is not polled', async () => {
    const c = setup()
    await toPart4(c)
    await waitFor(() => expect(c.installWatch).toHaveBeenCalledTimes(1))
    const vis = vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    await act(() => vi.advanceTimersByTimeAsync(60_000))
    expect(c.installWatch).toHaveBeenCalledTimes(1)
    vis.mockRestore()
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    expect(c.installWatch.mock.calls.length).toBeGreaterThan(1)
  })

  it('a failed poll shows a calm line and the poll goes on', async () => {
    const c = setup()
    c.installWatch.mockRejectedValueOnce(new ApiError(502, 'engine.unreachable'))
    await toPart4(c)
    expect(await screen.findByText(T('ui.install.poll_failed'))).toBeTruthy()
    c.installWatch.mockResolvedValue(view())
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    await waitFor(() => expect(screen.queryByText(T('ui.install.poll_failed'))).toBeNull())
  })

  it('after 30 minutes the check list appears and the search goes on', async () => {
    const c = setup()
    await toPart4(c)
    expect(screen.queryByText(T('ui.install.check_heading'))).toBeNull()
    await act(() => vi.advanceTimersByTimeAsync(31 * 60_000))
    expect(await screen.findByText(T('ui.install.check_heading'))).toBeTruthy()
    expect(screen.getByText(T('ui.install.elapsed.other', { n: 31 }), { exact: false })).toBeTruthy()
    const calls = c.installWatch.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(20_000))
    expect(c.installWatch.mock.calls.length).toBeGreaterThan(calls)
  })

  it('a ready instance leads to Find with its address connected', async () => {
    const c = setup()
    c.installWatch.mockResolvedValue(view({}, [{ name: 'homeassistant', url: 'http://10.0.0.5', version: '2026.11.2', state: 'ready' }]))
    await toPart4(c)
    fireEvent.click(await screen.findByRole('button', { name: new RegExp(T('ui.install.use_this')) }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith('http://10.0.0.5', true))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
  })

  it('"I already have Home Assistant" goes to Find', async () => {
    const c = setup()
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_one') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
  })

  it('Back goes to Welcome', async () => {
    const c = setup()
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.back') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('welcome'))
  })

  const ready = view({}, [{ name: 'homeassistant', url: 'http://10.0.0.5', version: '2026.11.2', state: 'ready' }])
  const useBtn = () => screen.findByRole('button', { name: new RegExp(T('ui.install.use_this')) })

  it('a rejected connect stays on the page and shows the error', async () => {
    const c = setup()
    c.installWatch.mockResolvedValue(ready)
    c.findConnect.mockRejectedValue(new ApiError(502, 'engine.unreachable'))
    await toPart4(c)
    fireEvent.click(await useBtn())
    await waitFor(() => expect(c.findConnect).toHaveBeenCalled())
    expect(await screen.findByRole('alert')).toBeTruthy()
    expect(c.goto).not.toHaveBeenCalled()
  })

  it('an answer that is not onboarded stays on the page with a plain line', async () => {
    const c = setup()
    c.installWatch.mockResolvedValue(ready)
    c.findConnect.mockResolvedValue({ base_url: 'http://10.0.0.5', onboarded: false })
    await toPart4(c)
    fireEvent.click(await useBtn())
    expect(await screen.findByText(T('ui.install.not_ready'))).toBeTruthy()
    expect(c.goto).not.toHaveBeenCalled()
  })

  it('a double click connects once; a good answer refreshes and goes to Find', async () => {
    const c = setup()
    c.installWatch.mockResolvedValue(ready)
    let done: (v: unknown) => void = () => {}
    c.findConnect.mockReturnValue(new Promise((r) => (done = r)))
    await toPart4(c)
    const b = await useBtn()
    fireEvent.click(b)
    fireEvent.click(b)
    expect(c.findConnect).toHaveBeenCalledTimes(1)
    await act(async () => done({ base_url: 'http://10.0.0.5', onboarded: true }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
    expect(c.getState).toHaveBeenCalled()
  })

  it('the elapsed time does not count a sleep: a jump of the clock adds at most twice the poll interval', async () => {
    const c = setup()
    await toPart4(c)
    await waitFor(() => expect(c.installWatch).toHaveBeenCalledTimes(1))
    vi.setSystemTime(Date.now() + 2 * 60 * 60_000)
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    expect(screen.queryByText(T('ui.install.check_heading'))).toBeNull()
    expect(screen.queryByText(T('ui.install.elapsed.other', { n: 120 }), { exact: false })).toBeNull()
  })

  it('the four lines stay readable in part 3, with the Imager openable again; part 4 closes them', async () => {
    const c = setup()
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written') }))
    expect(screen.getByText(T('ui.install.step.4'))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.open_again') }))
    await waitFor(() => expect(c.installOpen).toHaveBeenCalledTimes(2))
    fireEvent.click(btn('ui.install.pi_on'))
    await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
    expect(screen.queryByRole('button', { name: T('ui.install.open_again') })).toBeNull()
  })

  it('a hostile address never becomes a link', async () => {
    const bad = 'javascript:alert(1)'
    const c = setup(view({ installed: false, download_url: bad, page_url: bad }))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
    await screen.findByText(T('ui.install.imager_missing'))
    expect(document.querySelectorAll('a[href^="javascript"]').length).toBe(0)
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.install.download')) })).toBeNull()
    // And as the address of a found instance.
    sessionStorage.clear()
    const d = setup(view({}, [{ name: 'homeassistant', url: bad, version: '', state: 'onboarding' }]))
    d.installWatch.mockResolvedValue(view({}, [{ name: 'homeassistant', url: bad, version: '', state: 'onboarding' }]))
    await toPart4(d)
    await screen.findByText(T('ui.install.state.onboarding'))
    expect(document.querySelectorAll('a[href^="javascript"]').length).toBe(0)
  })

  describe('the same error twice in a row (W1)', () => {
    const fail = () => new ApiError(502, 'engine.imager_missing')

    it('one failure is the calm line; the same key twice shows the engine text, the poll goes on, a good round clears it', async () => {
      const c = setup()
      c.installWatch.mockRejectedValue(fail())
      await toPart4(c)
      expect(await screen.findByText(T('ui.install.poll_failed'))).toBeTruthy()
      expect(screen.queryByText('Imager not found')).toBeNull()
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      expect(await screen.findByText('Imager not found')).toBeTruthy()
      expect(screen.queryByText(T('ui.install.poll_failed'))).toBeNull()
      const calls = c.installWatch.mock.calls.length
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      expect(c.installWatch.mock.calls.length).toBeGreaterThan(calls)
      c.installWatch.mockResolvedValue(view())
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      await waitFor(() => expect(screen.queryByText('Imager not found')).toBeNull())
      expect(screen.queryByText(T('ui.install.poll_failed'))).toBeNull()
    })

    it('two different keys in a row do not raise the notice', async () => {
      const c = setup()
      c.installWatch.mockRejectedValueOnce(new ApiError(502, 'engine.imager_missing'))
      c.installWatch.mockRejectedValueOnce(new ApiError(502, 'engine.imager_running'))
      await toPart4(c)
      await screen.findByText(T('ui.install.poll_failed'))
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      expect(screen.queryByText('Imager not found')).toBeNull()
      expect(screen.queryByText('Imager is open, close it')).toBeNull()
      expect(screen.getByText(T('ui.install.poll_failed'))).toBeTruthy()
    })

    it('a success between two failures resets the count', async () => {
      const c = setup()
      c.installWatch.mockRejectedValueOnce(fail())
      c.installWatch.mockResolvedValueOnce(view())
      c.installWatch.mockRejectedValueOnce(fail())
      await toPart4(c)
      await screen.findByText(T('ui.install.poll_failed'))
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      expect(screen.queryByText('Imager not found')).toBeNull()
    })
  })

  describe('reload and storage (W2)', () => {
    it('part 2 offers a secondary button that moves on to part 3 without opening the Imager', async () => {
      const c = setup()
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
      const sec = await screen.findByRole('button', { name: T('ui.install.written_already') })
      expect(sec.className).toContain('ghost')
      expect(btn('ui.install.open').className).not.toContain('ghost')
      fireEvent.click(sec)
      expect(await screen.findByText(T('ui.install.pi.2'))).toBeTruthy()
      expect(c.installOpen).not.toHaveBeenCalled()
    })

    it('the secondary button is there when the Imager is missing or running too', async () => {
      await renderApp(setup(view({ installed: false })))
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
      expect(await screen.findByRole('button', { name: T('ui.install.written_already') })).toBeTruthy()
    })

    it('a reload returns to the same part', async () => {
      const c = setup()
      const first = await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written_already') }))
      await screen.findByText(T('ui.install.pi.2'))
      first.unmount()
      await renderApp(setup(at(2))) // the engine keeps the place: Raspberry Pi way, page 3 of 4
      expect(await screen.findByText(T('ui.install.pi.2'))).toBeTruthy()
      expect(screen.queryByRole('button', { name: T('ui.install.have_all') })).toBeNull()
    })

    it('in part 4 a reload keeps the part and the time the search has run', async () => {
      sessionStorage.setItem('plainhome-ai-connector.install.elapsed', String(29 * 60_000 + 55_000))
      const c = setup(at(3))
      await renderApp(c)
      await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
      expect(screen.getByText(T('ui.install.elapsed.other', { n: 29 }), { exact: false })).toBeTruthy()
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      expect(await screen.findByText(T('ui.install.check_heading'))).toBeTruthy()
    })

    it('stores only the time, under a namespaced key (the part lives in the engine)', async () => {
      await toPart4(setup())
      await waitFor(() => expect(sessionStorage.length).toBeGreaterThan(0))
      await act(() => vi.advanceTimersByTimeAsync(10_000))
      const keys = Object.keys(sessionStorage).sort()
      expect(keys).toEqual(['plainhome-ai-connector.install.elapsed'])
      for (const k of keys) expect(sessionStorage.getItem(k)).toMatch(/^\d+$/)
    })

    it('junk in storage is ignored', async () => {
      sessionStorage.setItem('plainhome-ai-connector.install.elapsed', 'abc')
      await renderApp(setup())
      expect(await screen.findByRole('button', { name: T('ui.install.have_all') })).toBeTruthy()
    })

    it.each([['have_one'], ['back']])('leaving for Find or Welcome (%s) clears the stored values', async (which) => {
      const c = setup()
      await toPart4(c)
      await waitFor(() => expect(sessionStorage.getItem('plainhome-ai-connector.install.elapsed')).not.toBeNull())
      fireEvent.click(which === 'back' ? screen.getByRole('button', { name: T('ui.common.back') }) : btn('ui.install.have_one'))
      await waitFor(() => expect(c.goto).toHaveBeenCalled())
      await waitFor(() => expect(Object.keys(sessionStorage).filter((k) => k.startsWith('plainhome-ai-connector.install.'))).toEqual([]))
    })

    it('storage that throws on every access changes nothing for the page', async () => {
      vi.spyOn(Storage.prototype, 'getItem').mockImplementation(() => {
        throw new Error('denied')
      })
      vi.spyOn(Storage.prototype, 'setItem').mockImplementation(() => {
        throw new Error('denied')
      })
      vi.spyOn(Storage.prototype, 'removeItem').mockImplementation(() => {
        throw new Error('denied')
      })
      const c = setup()
      await toPart4(c)
      await waitFor(() => expect(c.installWatch).toHaveBeenCalled())
      fireEvent.click(btn('ui.install.have_one'))
      await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
    })

    it('a missing sessionStorage changes nothing for the page', async () => {
      vi.spyOn(window, 'sessionStorage', 'get').mockImplementation(() => {
        throw new Error('no storage')
      })
      const c = setup()
      await toPart4(c)
      await waitFor(() => expect(c.installWatch).toHaveBeenCalled())
    })
  })
})
