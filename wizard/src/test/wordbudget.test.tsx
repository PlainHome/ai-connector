// The word budget (design 5.14): every page shows about 100 words with every fold closed.
// Cap 130 per page. Counted: the heading and every text of the main column. Not counted:
// buttons, the rail, rows made from the person's own data, and sentences that exist to be
// copied. A page over the cap must be named in OVER_CAP with an allowed reason.
import { fireEvent, screen } from '@testing-library/react'
import { writeFileSync } from 'node:fs'
import { describe, expect, it } from 'vitest'
import type { Assistant, BackupsView, ExposeView, JournalEntry } from '../api/types.ts'
import { BASE, fakeClient, FACTS_OS, INSTALL_WAYS, makeAssistant, makeInstallView, makeState, T } from './fixture.ts'
import { renderApp } from './render.tsx'

const CAP = 130
/** Pages allowed over the cap, each with one of the allowed reasons. */
const OVER_CAP: Record<string, 'emergency kit warning' | 'Full helper tick' | 'error state' | 'a risk that must be visible'> = {
  // Truth wins over the count: the Risk lines of the access cards must not understate (review fix round 1).
  access: 'a risk that must be visible',
  'access-full-ticked': 'a risk that must be visible',
  'access-no-supervisor': 'a risk that must be visible',
  'backups-kit-needed': 'emergency kit warning',
  'connect-broad': 'a risk that must be visible',
  // Full helper in place: what Undo leaves on the computer (the passwords file) is said before the Undo button.
  'done-full': 'a risk that must be visible',
}

// Person's own data, and sentences to be copied: not words of the page.
const OWN = ['style', 'script', 'button', 'select', '.sr-only', '#f-found .choice-list', '.journal', '.plan-list', '.expose-list', '.backup-places', '.idea-sentence', '.sayings', '.copy-line', '.board-sentence', '.try-say', 'svg', '[role="img"]']

function words(): number {
  const main = document.getElementById('main')?.cloneNode(true) as HTMLElement
  // A closed native <details> shows only its summary.
  for (const d of main.querySelectorAll('details:not([open])')) for (const c of Array.from(d.children)) if (c.tagName !== 'SUMMARY') c.remove()
  for (const el of main.querySelectorAll(OWN.join(','))) el.remove()
  const parts: string[] = []
  const walk = (n: Node) => {
    if (n.nodeType === 3) parts.push(n.textContent ?? '')
    else n.childNodes.forEach(walk)
    if (n.nodeType === 1) parts.push(' ')
  }
  walk(main)
  return parts.join('').split(/\s+/).filter(Boolean).length
}
const dump: Record<string, string> = {}
function record(name: string) {
  const main = document.getElementById('main') as HTMLElement
  dump[name] = `${words()}\n${main.textContent}`
  return words()
}

const noLinks = { installer_download: '', installer_releases: '', secure_boot_guide: '', ha_install_guide: '' }
const imager = { installed: true, running: false, download_url: 'https://dl.test/imager.exe', page_url: 'https://pi.test/software' }
const assistants: Assistant[] = [
  makeAssistant({ id: 'claude_code', installed: true, found: 'app', app_name: 'Claude', plan: { need: 'paid', smallest_plan: 'Pro', checked: '2026-11-23', note_key: 'ui.assistant.claude_code.plan_note' } }),
  makeAssistant({ id: 'codex', installed: true, found: 'app', app_name: 'ChatGPT' }),
  makeAssistant({ id: 'antigravity', installed: false, app_name: 'Antigravity' }),
]
const backupsOff: BackupsView = { automatic: false, existing: false, agents: [{ id: 'backup.local', name: 'This system', selected: true }], emergency_kit_needed: false, locations: [] }
const expose: ExposeView = { shared: [], rooms: [], other: [], locks: { devices: [], loose: [] } }
const entries: JournalEntry[] = [
  { id: 'c-claude_code', time: '2026-11-21T10:00:00Z', kind: 'config_file', target: '/x/c', text: 'test.engine.journal.token', params: { assistant_id: 'claude_code', assistant: 'Claude', name: 'tok' }, undone: false },
  { id: 'j1', time: '2026-11-21T10:00:00Z', kind: 'token', target: 't', text: 'test.engine.journal.token', params: { name: 'tok-1' }, undone: false },
]

// Install ways (plan 2026-12-02-install-ways, task 7): the chooser, the twelve guided pages of the mini PC
// way before the watch page, the virtual machine page and the shared watch page, each on Windows (the
// default system of the fixture) with every fold closed. Pictures are not words; their credit lines are.
const installAt = (way: 'pi' | 'minipc' | 'vm', pageId: string, system = 'windows') => async () => {
  const w = INSTALL_WAYS.find((x) => x.id === way)!
  const i = w.pages.findIndex((p) => p.id === pageId)
  if (i < 0) throw new Error(`no page ${way}/${pageId}`)
  const c = fakeClient(makeState('install'))
  c.getInstall.mockResolvedValue(makeInstallView({ way, page: i, system }))
  await renderApp(c)
  const heading = pageId === 'watch' ? T('ui.install.watch_heading') : T(`ui.install.${way}.${pageId}.title`)
  await screen.findByRole('heading', { name: heading })
}
const MINIPC_BEFORE_WATCH = INSTALL_WAYS.find((x) => x.id === 'minipc')!.pages.filter((p) => p.id !== 'watch').map((p) => p.id)

const results: Record<string, number> = {}
async function page(name: string, open: () => Promise<unknown>) {
  await open()
  results[name] = record(name)
}

describe('word budget', () => {
  const pages: [string, () => Promise<void>][] = [
    ['welcome', async () => { await renderApp(fakeClient(makeState('welcome'))); await screen.findByText(T('ui.welcome.key_warning')) }],
    ['install', async () => void (await renderApp((() => { const c = fakeClient(makeState('install')); c.getInstall.mockResolvedValue({ imager, found: [], way: 'pi', page: 0, links: noLinks }); return c })()))],
    ['find', async () => {
      const c = fakeClient(makeState('find'))
      c.discover.mockResolvedValue({ instances: [{ name: 'Home', base_url: BASE, version: '2026.11.2' }] })
      await renderApp(c)
      await screen.findAllByText('Home')
    }],
    ['install-2', async () => {
      const c = fakeClient(makeState('install'))
      c.getInstall.mockResolvedValue({ imager, found: [], way: 'pi', page: 0, links: noLinks })
      c.installOpen.mockResolvedValue({ imager: { ...imager, running: true }, found: [], way: 'pi', page: 0, links: noLinks })
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.open') }))
      await screen.findByText(T('ui.install.step.1'))
    }],
    ['install-3', async () => {
      const c = fakeClient(makeState('install'))
      c.getInstall.mockResolvedValue({ imager, found: [], way: 'pi', page: 0, links: noLinks })
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written_already') }))
      await screen.findByText(T('ui.install.pi.1'))
    }],
    ['install-4', async () => {
      const c = fakeClient(makeState('install'))
      c.getInstall.mockResolvedValue({ imager, found: [], way: 'pi', page: 0, links: noLinks })
      c.installWatch.mockResolvedValue({ imager, way: 'pi', page: 0, links: noLinks, found: [{ name: 'homeassistant', url: 'http://10.0.0.5', version: '', state: 'onboarding' }] })
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.have_all') }))
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.written_already') }))
      fireEvent.click(await screen.findByRole('button', { name: T('ui.install.pi_on') }))
      await screen.findByText(T('ui.install.state.onboarding'))
    }],
    ['install-way', async () => {
      const c = fakeClient(makeState('install'))
      c.getInstall.mockResolvedValue(makeInstallView({ way: '', page: 0 }))
      await renderApp(c)
      await screen.findByRole('heading', { name: T('ui.install.way.heading') })
    }],
    ...MINIPC_BEFORE_WATCH.map((id): [string, () => Promise<void>] => [`install-minipc-${id}`, installAt('minipc', id)]),
    ['install-minipc-admin-linux', installAt('minipc', 'admin', 'linux')],
    ['install-minipc-disk-linux', installAt('minipc', 'disk', 'linux')],
    ['install-minipc-download-darwin', installAt('minipc', 'download', 'darwin')],
    ['install-vm-outline', installAt('vm', 'outline')],
    ['install-watch-minipc', installAt('minipc', 'watch')],
    ['backup-done', async () => {
      const c = fakeClient(makeState('backup', { facts: FACTS_OS }))
      c.backupStatus.mockResolvedValue({ state: 'done', name: 'safety 1', size: 1000000, copy: { state: 'idle', folder: '/home/u/Downloads' } } as never)
      await renderApp(c)
      await screen.findByText(T('ui.backup.done'))
    }],
    ['signin', async () => { await renderApp(fakeClient(makeState('signin', { base_url: BASE }))); await screen.findByText(T('ui.signin.password_note')) }],
    ['check', async () => {
      const c = fakeClient(makeState('check'))
      c.check.mockResolvedValue({ ok: true, facts: FACTS_OS, problems: [] })
      await renderApp(c)
      await screen.findByText(T('ui.check.all_good'))
    }],
    ['backup', async () => { await renderApp(fakeClient(makeState('backup', { facts: FACTS_OS }))); await screen.findByText(T('ui.backup.point.1')) }],
    ['assistants', async () => {
      const c = fakeClient(makeState('assistants', { facts: FACTS_OS }))
      c.getAssistants.mockResolvedValue({ assistants })
      await renderApp(c)
      await screen.findByText(T('ui.assistant.claude_code.desc'))
    }],
    ['access', async () => { await renderApp(fakeClient(makeState('access', { facts: FACTS_OS }))); await screen.findByText(T('ui.access.control.short_risk')) }],
    ['access-full-ticked', async () => {
      await renderApp(fakeClient(makeState('access', { facts: FACTS_OS })))
      fireEvent.click(await screen.findByLabelText(T('ui.access.full.title')))
      fireEvent.click(await screen.findByLabelText(T('ui.access.full.confirm')))
    }],
    ['access-no-supervisor', async () => { await renderApp(fakeClient(makeState('access', { facts: { ...FACTS_OS, has_supervisor: false } }))); await screen.findByText(T('ui.access.full.needs_os')) }],
    ['backups-kit-needed', async () => {
      const c = fakeClient(makeState('backups', { facts: FACTS_OS }))
      c.getBackups.mockResolvedValue({ ...backupsOff, automatic: true, existing: true, encrypted: true, emergency_kit_needed: true, schedule: 'daily' } as BackupsView)
      await renderApp(c)
      await screen.findByText(T('ui.backups.kit_warning'))
    }],
    ['backup-failed', async () => {
      const c = fakeClient(makeState('backup', { facts: FACTS_OS }))
      c.backupStatus.mockResolvedValue({ state: 'failed', error: 'test.engine.backup_failed' })
      await renderApp(c)
      await screen.findByText(T('ui.backup.failed'))
    }],
    ['connect', async () => {
      const c = fakeClient(makeState('assistants', { facts: FACTS_OS }))
      c.getAssistants.mockResolvedValue({ assistants })
      c.getExpose.mockResolvedValue(expose)
      await renderApp(c)
      fireEvent.click(await screen.findByRole('checkbox', { name: new RegExp(T('ui.assistant.claude_code.name')) }))
      fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
      fireEvent.click(await screen.findByLabelText(T('ui.access.control.title')))
      fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
      await screen.findByRole('heading', { level: 1, name: T('step.connect.title') })
      await screen.findByText(T('ui.connect.share_short'))
    }],
    ['connect-broad', async () => {
      const c = fakeClient(makeState('assistants', { facts: FACTS_OS }))
      c.getAssistants.mockResolvedValue({ assistants })
      c.getExpose.mockResolvedValue({ ...expose, ungrouped: true } as ExposeView)
      c.getMcp.mockResolvedValue({ entry: 'ours', scope: 'broad' } as never)
      await renderApp(c)
      fireEvent.click(await screen.findByRole('checkbox', { name: new RegExp(T('ui.assistant.claude_code.name')) }))
      fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
      fireEvent.click(await screen.findByLabelText(T('ui.access.control.title')))
      fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
      await screen.findByText(T('ui.connect.mcp_broad'))
    }],
    ['backups', async () => {
      const c = fakeClient(makeState('backups', { facts: FACTS_OS }))
      c.getBackups.mockResolvedValue(backupsOff)
      await renderApp(c)
      await screen.findByRole('button', { name: T('ui.backups.turn_on') })
    }],
    ['done', async () => {
      const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, can_visit: ['backups', 'access', 'assistants'] }))
      c.getJournal.mockResolvedValue({ entries })
      await renderApp(c)
      await screen.findByText(T('ui.done.inplace.assistants', { names: 'Claude' }))
    }],
    ['done-full', async () => {
      // Full helper in place: the copy of the settings stays after Undo, and that is said in view
      const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS, can_visit: ['backups', 'access', 'assistants'] }))
      c.getJournal.mockResolvedValue({
        entries: [
          ...entries,
          { id: 'p1', time: '2026-11-21T10:00:00Z', kind: 'profile', target: 'p', text: 'x', params: { address: BASE, name: 'p' }, undone: false },
          { id: 'w1', time: '2026-11-21T10:00:00Z', kind: 'workdir', target: '/home/u/ha-config', text: 'x', params: { folder: '/home/u/ha-config' }, undone: false },
        ],
      })
      await renderApp(c)
      await screen.findByText(T('ui.done.undo_stays'))
    }],
    ['prompts', async () => {
      const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS }))
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.guide.done_button') }))
      await screen.findByRole('heading', { level: 1, name: T('ui.guide.prompts_title') })
    }],
    ['boards', async () => {
      const c = fakeClient(makeState('done', { base_url: BASE, facts: FACTS_OS }))
      await renderApp(c)
      fireEvent.click(screen.getAllByRole('button', { name: T('ui.guide.boards_title') })[0])
      await screen.findByRole('heading', { level: 1, name: T('ui.guide.boards_title') })
    }],
  ]

  it('the install pages the budget covers are the twelve before watch', () => {
    expect(MINIPC_BEFORE_WATCH).toHaveLength(12)
  })

  for (const [name, open] of pages) {
    it(`${name} stays within ${CAP} words with every fold closed`, async () => {
      await page(name, open)
      if (process.env.WORDS_DUMP) writeFileSync(`${process.env.WORDS_DUMP}/${name}.txt`, dump[name])
      const n = results[name]
      if (process.env.WORDS_DUMP) writeFileSync(`${process.env.WORDS_DUMP}/${name}.count`, String(n))
      if (name in OVER_CAP) expect(n, `${name} is on the over-cap list but is within the cap`).toBeGreaterThan(CAP)
      else expect(n, `${name} has ${n} visible words`).toBeLessThanOrEqual(CAP)
    })
  }
})
