// Beta.2 task 8: DESIGN.md says one main button per page. The wizard's main button is `.btn.primary`.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { BASE, fakeClient, makeAssistant, makeInstallView, makeState, T } from './test/fixture.ts'
import { renderApp } from './test/render.tsx'
import { engineAt, pageIndex } from './test/installways.ts'
import { STEP_IDS } from './api/types.ts'
import type { BackupsView, Change, ExposeView, JournalEntry } from './api/types.ts'

afterEach(() => {
  localStorage.clear()
  vi.unstubAllGlobals()
})

describe('one main button per page', () => {
  for (const id of STEP_IDS) {
    it(`step ${id} shows at most one .btn.primary`, async () => {
      await renderApp(fakeClient(makeState(id)))
      const found = Array.from(document.querySelectorAll('.btn.primary')).map((b) => (b.textContent ?? '').trim())
      expect(found, `main buttons: ${JSON.stringify(found)}`).toHaveLength(Math.min(found.length, 1))
    })
  }
})

/** The labels of the main buttons on the whole page. */
const primaries = () => Array.from(document.querySelectorAll('.btn.primary')).map((b) => (b.textContent ?? '').trim())
const btn = (name: string | RegExp) => screen.getByRole('button', { name }) as HTMLButtonElement
const isPrimary = (b: HTMLElement) => b.classList.contains('primary')
const onlyMain = (label: string) => {
  const found = primaries()
  const msg = `main buttons: ${JSON.stringify(found)}`
  expect(found, msg).toHaveLength(1)
  expect(found[0].startsWith(label), msg).toBe(true)
}

describe('one main button in every state, on the next required action', () => {
  const plan: Change[] = [{ kind: 'token', target: 't', text: 'test.engine.change.token', params: { name: 'tok-1' } }]
  const view: ExposeView = { shared: [], rooms: [], other: [], locks: { devices: [], loose: [] } }
  async function atConnect() {
    const c = fakeClient(makeState('assistants'))
    c.getAssistants.mockResolvedValue({ assistants: [makeAssistant({ id: 'claude_code', installed: true, found: 'app' })] })
    c.getExpose.mockResolvedValue(view)
    c.connectPlan.mockResolvedValue({ plan_id: 'plan-1', changes: plan })
    c.connectApply.mockImplementation(async () => {
      c.engine.setStep('connect', 'done')
      return { changes: plan.map((p) => ({ ...p, ok: true })), verify: { claude_code: { ok: true, tools: 3 } } }
    })
    await renderApp(c)
    fireEvent.click(await screen.findByRole('checkbox', { name: new RegExp(T('ui.assistant.claude_code.name')) }))
    fireEvent.click(btn(T('ui.common.next')))
    fireEvent.click(await screen.findByLabelText(T('ui.access.control.title')))
    fireEvent.click(btn(T('ui.common.next')))
    await screen.findByRole('heading', { level: 1, name: T('step.connect.title') })
    return c
  }

  it('Connect, choose phase: Review is the main button, Next is plain', async () => {
    await atConnect()
    await screen.findByRole('button', { name: T('ui.connect.review') })
    onlyMain(T('ui.connect.review'))
    expect(isPrimary(btn(T('ui.common.next')))).toBe(false)
  })
  it('Connect, planned phase: Apply is the main button, Continue is plain', async () => {
    await atConnect()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.review') }))
    await screen.findByRole('button', { name: T('ui.connect.apply') })
    onlyMain(T('ui.connect.apply'))
    expect(isPrimary(btn(T('ui.common.next')))).toBe(false)
  })
  it('Connect, applied: Continue is the main button', async () => {
    await atConnect()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.review') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    await screen.findByText(T('ui.connect.applied_ok'))
    await waitFor(() => expect(btn(T('ui.common.next')).disabled).toBe(false))
    onlyMain(T('ui.common.next'))
  })

  it('Backups, offer mode: Turn on is the main button, Skip is plain', async () => {
    const off: BackupsView = { automatic: false, existing: false, agents: [{ id: 'backup.local', name: 'This system', selected: true }], emergency_kit_needed: false, locations: [] }
    const c = fakeClient(makeState('backups'))
    c.getBackups.mockResolvedValue(off)
    await renderApp(c)
    await screen.findByRole('button', { name: T('ui.backups.turn_on') })
    onlyMain(T('ui.backups.turn_on'))
    const skip = btn(new RegExp(`^(${T('ui.common.next')}|${T('ui.backups.skip')})$`))
    expect(isPrimary(skip)).toBe(false)
  })

  it('Done, try-it card showing: It worked is the main button, Finish is plain and enabled', async () => {
    const entry: JournalEntry = {
      id: 'c-codex', time: '2026-11-21T10:00:00Z', kind: 'config_file', target: '/x/codex', text: 'test.engine.journal.token',
      params: { assistant_id: 'codex', assistant: 'codex', name: 'codex', address: BASE }, undone: false,
    }
    const c = fakeClient(makeState('done', { base_url: BASE }))
    c.getJournal.mockResolvedValue({ entries: [entry] })
    await renderApp(c)
    await screen.findByRole('button', { name: T('ui.try.worked') })
    onlyMain(T('ui.try.worked'))
    const fin = btn(T('ui.done.finish'))
    expect(isPrimary(fin)).toBe(false)
    expect(fin.disabled).toBe(false)
  })

  it('Install, watch page with a new instance ready: only "Continue with this Home Assistant" is main, GuidedWay nav included', async () => {
    const w = 'minipc'
    const c = engineAt(w, pageIndex(w, 'watch'))
    const found = [{ name: 'Home-2', url: 'http://192.0.2.20:8123', version: '2026.12.0', state: 'ready', mark: 'new' }]
    c.installWatch.mockResolvedValue(makeInstallView({ way: w, page: pageIndex(w, 'watch'), found } as never))
    await renderApp(c)
    await screen.findByText('Home-2')
    onlyMain(T('ui.install.use_this'))
  })

  it('Backup, failed state: Retry is the main button, the disabled Continue is not', async () => {
    const c = fakeClient(makeState('backup'))
    c.backupStatus.mockResolvedValue({ state: 'failed', error: 'test.engine.backup_failed' })
    await renderApp(c)
    await screen.findByRole('button', { name: T('ui.common.retry') })
    onlyMain(T('ui.common.retry'))
    const cont = btn(T('ui.common.next'))
    expect(cont.disabled).toBe(true)
    expect(isPrimary(cont)).toBe(false)
  })
})
