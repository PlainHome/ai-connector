// The catalogue keys of the install ways, written out in full so that every key can be found in the code
// (src/i18n.test.ts looks for each English key by its literal name). The texts themselves live only in
// catalog/locales/<lang>/ui.json; the pages and their order live in catalog/installways.json.
import type { InstallWayId } from '../../api/types.ts'

export interface PageTexts {
  title: string
  body: string
  next: string
  different: string
}

/** The four texts of every guided page before the watch page, by "<way>.<page>". */
export const PAGE_TEXTS: Record<string, PageTexts> = {
  'minipc.need': { title: 'ui.install.minipc.need.title', body: 'ui.install.minipc.need.body', next: 'ui.install.minipc.need.next', different: 'ui.install.minipc.need.different' },
  'minipc.download': { title: 'ui.install.minipc.download.title', body: 'ui.install.minipc.download.body', next: 'ui.install.minipc.download.next', different: 'ui.install.minipc.download.different' },
  'minipc.smartscreen': { title: 'ui.install.minipc.smartscreen.title', body: 'ui.install.minipc.smartscreen.body', next: 'ui.install.minipc.smartscreen.next', different: 'ui.install.minipc.smartscreen.different' },
  'minipc.setup': { title: 'ui.install.minipc.setup.title', body: 'ui.install.minipc.setup.body', next: 'ui.install.minipc.setup.next', different: 'ui.install.minipc.setup.different' },
  'minipc.choose': { title: 'ui.install.minipc.choose.title', body: 'ui.install.minipc.choose.body', next: 'ui.install.minipc.choose.next', different: 'ui.install.minipc.choose.different' },
  'minipc.admin': { title: 'ui.install.minipc.admin.title', body: 'ui.install.minipc.admin.body', next: 'ui.install.minipc.admin.next', different: 'ui.install.minipc.admin.different' },
  'minipc.stick': { title: 'ui.install.minipc.stick.title', body: 'ui.install.minipc.stick.body', next: 'ui.install.minipc.stick.next', different: 'ui.install.minipc.stick.different' },
  'minipc.close': { title: 'ui.install.minipc.close.title', body: 'ui.install.minipc.close.body', next: 'ui.install.minipc.close.next', different: 'ui.install.minipc.close.different' },
  'minipc.secureboot': { title: 'ui.install.minipc.secureboot.title', body: 'ui.install.minipc.secureboot.body', next: 'ui.install.minipc.secureboot.next', different: 'ui.install.minipc.secureboot.different' },
  'minipc.boot': { title: 'ui.install.minipc.boot.title', body: 'ui.install.minipc.boot.body', next: 'ui.install.minipc.boot.next', different: 'ui.install.minipc.boot.different' },
  'minipc.disk': { title: 'ui.install.minipc.disk.title', body: 'ui.install.minipc.disk.body', next: 'ui.install.minipc.disk.next', different: 'ui.install.minipc.disk.different' },
  'minipc.restart': { title: 'ui.install.minipc.restart.title', body: 'ui.install.minipc.restart.body', next: 'ui.install.minipc.restart.next', different: 'ui.install.minipc.restart.different' },
  'vm.outline': { title: 'ui.install.vm.outline.title', body: 'ui.install.vm.outline.body', next: 'ui.install.vm.outline.next', different: 'ui.install.vm.outline.different' },
}

/** A sentence a person must meet before the thing it warns about: shown in the page, never in a fold. */
export const WARN_BEFORE_BODY: Record<string, string> = {
  'minipc.restart': 'ui.install.minipc.restart.stick_out',
  'minipc.stick': 'ui.install.minipc.stick.unplug',
}
export const WARN_AFTER_BODY: Record<string, string> = {
  'minipc.need': 'ui.install.minipc.need.not_this_pc',
  'minipc.admin': 'ui.install.minipc.admin.behind',
  'minipc.disk': 'ui.install.minipc.disk.two_disks',
  'minipc.secureboot': 'ui.install.minipc.secureboot.windows',
}

/** Extra sentences on a page, after its body. Without systems: every system; with: only those. */
export const PAGE_EXTRA: Record<string, { key: string; systems?: string[]; first?: boolean }[]> = {
  'minipc.setup': [{ key: 'ui.install.minipc.setup.follow' }],
  'minipc.admin': [
    { key: 'ui.install.minipc.admin.stick_in', systems: ['darwin'], first: true },
    { key: 'ui.install.minipc.admin.mac', systems: ['darwin'] },
  ],
  'minipc.close': [{ key: 'ui.install.minipc.close.almost', first: true }, { key: 'ui.install.minipc.close.mac_eject', systems: ['darwin'], first: true }],
}

/** Pages whose own body is not shown on these systems (the extra text replaces it). */
export const BODY_NOT_ON: Record<string, string[]> = { 'minipc.admin': ['darwin'] }

/** Warnings that do not apply on these systems. */
export const WARN_NOT_ON: Record<string, string[]> = { 'minipc.admin': ['darwin'] }

export const WAY_TEXTS: Record<InstallWayId, { title: string; short: string }> = {
  pi: { title: 'ui.install.way.pi.title', short: 'ui.install.way.pi.short' },
  minipc: { title: 'ui.install.way.minipc.title', short: 'ui.install.way.minipc.short' },
  vm: { title: 'ui.install.way.vm.title', short: 'ui.install.way.vm.short' },
}

/** "Not yet tried from …", by the system the engine reports. */
export const UNTRIED: Record<string, string> = {
  darwin: 'ui.install.untried.darwin',
  linux: 'ui.install.untried.linux',
}

/** The line on a page marked untried when the system is not one of the above. */
export const UNTRIED_UNKNOWN = 'ui.install.untried.unknown'

/** The words on the button of a page that opens a link, by the link's name in InstallView.links. */
export const LINK_LABELS: Record<string, string> = {
  installer_download: 'ui.install.link.installer_download',
  secure_boot_guide: 'ui.install.link.secure_boot_guide',
  ha_install_guide: 'ui.install.link.ha_install_guide',
}

/** The checks shown after a long wait, per way. The Raspberry Pi keeps the first list. */
export const CHECKS: Record<InstallWayId, string[]> = {
  pi: ['ui.install.check.1', 'ui.install.check.2', 'ui.install.check.3', 'ui.install.check.4'],
  minipc: ['ui.install.check.minipc.1', 'ui.install.check.minipc.2', 'ui.install.check.minipc.3', 'ui.install.check.minipc.4'],
  vm: ['ui.install.check.vm.1', 'ui.install.check.vm.2', 'ui.install.check.vm.3'],
}

export const isWayId = (s: string): s is InstallWayId => Object.hasOwn(WAY_TEXTS, s)
