// HIGH-05, the wizard half (written by the reviewer): an instance chosen from the
// list the install step found is a found pick, so the engine is told found: true.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { InstallView } from '../api/types.ts'
import { fakeClient, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const imager: InstallView['imager'] = { installed: true, running: false, download_url: 'https://dl.test/imager.exe', page_url: 'https://pi.test/software' }
const ready: InstallView = { imager, way: 'pi', page: 0, system: 'windows', links: { installer_download: '', installer_releases: '', secure_boot_guide: '', ha_install_guide: '' }, found: [{ name: 'homeassistant', url: 'http://10.0.0.5', version: '2026.11.2', state: 'ready' }] }
const btn = (key: string) => screen.getByRole('button', { name: T(key) })
const useBtn = () => screen.findByRole('button', { name: new RegExp(T('ui.install.use_this')) })

async function toPart4(c: ReturnType<typeof fakeClient>) {
  await renderApp(c)
  fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
  fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
  fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written') }))
  fireEvent.click(btn('ui.install.pi_on'))
  await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
}

function setup() {
  const c = fakeClient(makeState('install'))
  c.getInstall.mockResolvedValue(ready)
  c.installOpen.mockResolvedValue({ ...ready, imager: { ...imager, running: true } })
  c.installWatch.mockResolvedValue(ready)
  return c
}

describe('Install: where the address came from', () => {
  beforeEach(() => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    sessionStorage.clear()
  })
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  it('choosing a found instance sends found: true, once', async () => {
    const c = setup()
    await toPart4(c)
    fireEvent.click(await useBtn())
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith('http://10.0.0.5', true))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
    expect(c.findConnect).toHaveBeenCalledTimes(1)
  })

  it('choosing again after a failed try sends found: true again', async () => {
    const c = setup()
    c.findConnect.mockRejectedValueOnce(new ApiError(502, 'engine.unreachable'))
    await toPart4(c)
    fireEvent.click(await useBtn())
    await screen.findByRole('alert')
    fireEvent.click(await useBtn())
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(2))
    expect(c.findConnect.mock.calls).toEqual([
      ['http://10.0.0.5', true],
      ['http://10.0.0.5', true],
    ])
  })
})
