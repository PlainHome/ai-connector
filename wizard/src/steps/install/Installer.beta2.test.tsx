// Beta.2 task 6: the download button carries the version, the Mac's password question is announced on a
// Mac only, and the setup page asks the person to keep the window beside the Installer. Assumed keys:
// ui.install.minipc.admin.mac, ui.install.minipc.setup.follow; links.installer_version from the engine.
import { cleanup } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { T } from '../../test/fixture.ts'
import { LINKS_VIEW, mainText, openPage, type Sys } from '../../test/installways.ts'

const links = { ...LINKS_VIEW, installer_version: '1.0.0-beta.2' } as typeof LINKS_VIEW
const straight = (s: string) => s.replace(/[“”]/g, '"').replace(/[‘’]/g, "'")
const main = () => straight(mainText())
const MAC = 'Home Assistant Installer wants to make changes. Enter your password to allow this.'

beforeEach(() => sessionStorage.clear())

describe('Installer beta.2 pages', () => {
  it('the download button says the version, filled in', async () => {
    await openPage('minipc', 'download', 'windows', { links })
    const a = document.querySelector<HTMLAnchorElement>(`#main a[href="${LINKS_VIEW.installer_download}"]`)!
    expect(a.textContent).toContain('Download Home Assistant Installer 1.0.0-beta.2')
    expect(a.textContent).not.toMatch(/\{version\}/)
  })

  it('on a Mac the admin page shows the Mac password text', async () => {
    await openPage('minipc', 'admin', 'darwin', { links })
    expect(main()).toContain(straight(T('ui.install.minipc.admin.mac')))
    expect(main()).toContain(MAC)
    expect(main()).toContain('not your Home Assistant password')
  })

  it('on a Mac the admin page still tells the person to put the USB stick in', async () => {
    await openPage('minipc', 'admin', 'darwin', { links })
    expect(main()).toContain('Put the USB stick in this computer.')
  })

  it('the Windows-only "behind your other windows" warning is on Windows and not on a Mac', async () => {
    const behind = straight(T('ui.install.minipc.admin.behind'))
    await openPage('minipc', 'admin', 'windows', { links })
    expect(main()).toContain(behind)
    cleanup()
    await openPage('minipc', 'admin', 'darwin', { links })
    expect(main()).not.toContain(behind)
    expect(main()).not.toContain('taskbar')
  })

  it('on Windows the admin page shows the Windows text and not the Mac text', async () => {
    await openPage('minipc', 'admin', 'windows', { links })
    expect(main()).toContain(straight(T('ui.install.minipc.admin.body')))
    expect(main()).toContain('Restart as administrator')
    expect(main()).not.toContain(MAC)
    expect(main()).not.toContain('password you use to log in to this Mac')
  })

  it.each(['windows', 'darwin', 'linux'] as Sys[])('the setup page asks to keep the window beside the Installer, on %s', async (sys) => {
    await openPage('minipc', 'setup', sys, { links })
    expect(main()).toContain('Keep this window next to the Installer and follow along page by page.')
    cleanup()
  })

  const ALMOST = `On the Installer's "Almost there" page you can press Next. It then looks for your new Home Assistant; you may press Skip and Close, because this program finds it for you. Do not use the Installer's link to open Home Assistant: on a network with another Home Assistant it may open the wrong one.`
  const EJECT = 'Your Mac may say it cannot read the USB stick. Choose Eject, not Initialize.'

  it.each(['windows', 'darwin', 'linux'] as Sys[])('the "Almost there" page (close) explains Next, Skip, Close and the link, on %s', async (sys) => {
    await openPage('minipc', 'close', sys, { links })
    expect(main()).toContain(ALMOST)
    cleanup()
  })

  it('the Mac eject sentence is on the close page on a Mac only', async () => {
    await openPage('minipc', 'close', 'darwin', { links })
    expect(main()).toContain(EJECT)
    cleanup()
    for (const sys of ['windows', 'linux'] as Sys[]) {
      await openPage('minipc', 'close', sys, { links })
      expect(main(), sys).not.toContain(EJECT)
      expect(main(), sys).not.toContain('Eject')
      cleanup()
    }
  })
})
