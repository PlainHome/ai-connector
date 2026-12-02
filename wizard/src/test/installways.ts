// Helpers for the install-ways tests (plan 2026-12-02-install-ways, tasks 5 to 7). Not a test file.
import { act, screen } from '@testing-library/react'
import { INSTALL_WAYS, fakeClient, makeInstallView, makePromise, makeState, T } from './fixture.ts'
import { renderApp } from './render.tsx'
import type { InstallPage, InstallView, InstallWay, InstallWayId } from '../api/types.ts'
import installWaysData from '../../../catalog/installways.json'

export type Sys = 'windows' | 'darwin' | 'linux'
export const SYSTEMS: Sys[] = ['windows', 'darwin', 'linux']

/** Addresses that are in no source file: the page must use the ones the engine sends. */
export const LINKS_VIEW: InstallView['links'] = {
  installer_download: 'https://links.example.org/go/installer-for-this-system',
  installer_releases: 'https://links.example.org/all-releases',
  secure_boot_guide: 'https://links.example.org/guides/secure-boot-here',
  ha_install_guide: 'https://links.example.org/guides/ha-install-here',
}

export const way = (id: InstallWayId): InstallWay => INSTALL_WAYS.find((w) => w.id === id)!
export const pageIndex = (w: InstallWayId, id: string) => way(w).pages.findIndex((p) => p.id === id)

/** Pages of a way as a person on this system meets them (a page limited to other systems is skipped). */
export const shownOn = (p: InstallPage, sys: Sys) => !p.systems || p.systems.includes(sys)
/** Index of the page after / before page i on this system, or -1. */
export function step(w: InstallWayId, i: number, dir: 1 | -1, sys: Sys): number {
  const pages = way(w).pages
  for (let j = i + dir; j >= 0 && j < pages.length; j += dir) if (shownOn(pages[j], sys)) return j
  return -1
}

interface ShotData { id: string; file: string; credit: 'hai' | 'windows' | 'none' }
export const SHOT_DATA = (installWaysData as unknown as { shots: ShotData[] }).shots

/** The heading a page shows. The watch page is the shared one. */
export const titleOf = (w: InstallWayId, pageId: string) => (pageId === 'watch' ? T('ui.install.watch_heading') : T(`ui.install.${w}.${pageId}.title`))

/** A fake engine that reports a saved place (or none, '') on a system; opens the install step. */
export function engineAt(w: InstallWayId | '', page: number, sys: Sys = 'windows', over: Partial<InstallView> & { system?: string } = {}) {
  const c = fakeClient(makeState('install'))
  c.getInstall.mockResolvedValue(makeInstallView({ way: w, page, links: LINKS_VIEW, system: sys, ...over }))
  // The privacy page's system is deliberately not the one the install view reports: the pages must take
  // it from the install view (InstallView.system), never from this call.
  c.getPromise.mockResolvedValue(makePromise({ system: 'plan9' }))
  return c
}

/** Renders the app on a saved page and waits for its heading. */
export async function openPage(w: InstallWayId, pageId: string, sys: Sys = 'windows', over: Partial<InstallView> & { system?: string } = {}) {
  const c = engineAt(w, pageIndex(w, pageId), sys, over)
  const r = await renderApp(c)
  await screen.findByRole('heading', { name: titleOf(w, pageId) })
  await systemKnown()
  return { c, ...r }
}

/** The system comes with the install view now, so only a moment to settle is needed. */
export async function systemKnown() {
  await act(async () => {
    await new Promise((r) => setTimeout(r, 25))
  })
}

/** The element is in the page and not inside a fold that is shut. */
export function isVisible(el: Element | null): boolean {
  return !!el && el.isConnected && !el.closest('.fold:not(.is-open)') && !el.closest('[hidden]') && !el.closest('details:not([open])')
}
/** The text is shown on the page, not behind a closed fold. */
export function visibleText(text: string | RegExp): boolean {
  const els = screen.queryAllByText(text)
  return els.length > 0 && els.every(isVisible)
}
export const mainText = () => (document.getElementById('main')?.textContent ?? '').replace(/\s+/g, ' ')
