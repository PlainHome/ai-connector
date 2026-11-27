import { act, fireEvent, screen, within } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { Assistant } from '../api/types.ts'
import { fakeClient, makeState, T, texts } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'
import { MAX_WATCH_MS, POLL_MS } from './Assistants.tsx'

const plan = (over: Partial<Assistant['plan']> = {}): Assistant['plan'] => ({ need: 'free', checked: '2026-11-23', note_key: 'ui.assistant.codex.plan_note', ...over })
const base = {
  supported: true,
  entry: 'absent' as const,
  sign_up_url: 'https://signup.example.test/',
  price_url: 'https://price.example.test/',
  maker: 'Acme',
}
const list: Assistant[] = [
  { ...base, id: 'claude_code', installed: true, found: 'app', entry: 'ours', config_path: '/home/u/.claude.json', download_url: 'https://example.test/cc', app_name: 'Claude',
    description_key: 'ui.assistant.claude_code.desc', plan: plan({ need: 'paid', smallest_plan: 'Pro', note_key: 'ui.assistant.claude_code.plan_note' }) },
  { ...base, id: 'antigravity', installed: false, download_url: 'https://example.test/ag', app_name: 'Antigravity',
    description_key: 'ui.assistant.antigravity.desc', plan: plan({ need: 'unknown', note_key: 'ui.assistant.antigravity.plan_note' }) },
  { ...base, id: 'codex', installed: true, found: 'cli', entry: 'foreign', config_path: '/home/u/.codex/config.toml', download_url: 'https://example.test/cx', app_name: 'ChatGPT',
    description_key: 'ui.assistant.codex.desc', plan: plan({ need: 'free' }) },
]
const next = () => screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement
const card = (id: string) => document.querySelector(`[data-assistant="${id}"]`) as HTMLElement

describe('Assistants', () => {
  beforeEach(() => vi.useFakeTimers({ shouldAdvanceTime: true }))
  afterEach(() => {
    vi.useRealTimers()
    vi.restoreAllMocks()
  })

  async function open(l: Assistant[] = list) {
    const c = fakeClient(makeState('assistants'))
    c.getAssistants.mockResolvedValue({ assistants: l })
    await renderApp(c)
    await screen.findByText(T('ui.assistant.claude_code.desc'))
    return c
  }

  describe('the "your picks are gone" notice', () => {
    afterEach(() => window.sessionStorage.clear())
    const openDone = async () => {
      const c = fakeClient(makeState('assistants', { steps: { ...makeState('assistants').steps, assistants: 'done' } }))
      c.getAssistants.mockResolvedValue({ assistants: list })
      await renderApp(c)
      await screen.findByText(T('ui.assistant.claude_code.desc'))
    }

    it('is not shown on the first visit after the program was restarted: nothing was lost', async () => {
      window.sessionStorage.clear()
      await openDone()
      expect(screen.queryByText(T('ui.assistants.reloaded'))).toBeNull()
    })

    it('is shown after a reload that really lost picks made in this session', async () => {
      // picks were made in this session (the page marks it), then the page was reloaded: choices are empty again
      const { unmount } = await (async () => {
        const c = fakeClient(makeState('assistants'))
        c.getAssistants.mockResolvedValue({ assistants: list })
        const r = await renderApp(c)
        await screen.findByText(T('ui.assistant.claude_code.desc'))
        return r
      })()
      expect(window.sessionStorage.getItem('plainhome-ai-connector.assistants.picked')).toBe('1') // a default pick was made
      unmount()
      await openDone()
      expect(screen.getByText(T('ui.assistants.reloaded'))).toBeTruthy()
    })
  })

  it('one card per assistant: name, one sentence, cost, state; the account and the price page are behind Details', async () => {
    await open()
    expect(screen.queryByText(T('ui.assistants.account_heading'))).toBeNull()
    openFolds()
    for (const id of ['claude_code', 'antigravity', 'codex'] as const) {
      const c = within(card(id))
      expect(c.getByText(T(`ui.assistant.${id}.name`))).toBeTruthy()
      expect(c.getByText(T(`ui.assistant.${id}.desc`))).toBeTruthy()
      expect(c.getByText(T('ui.assistants.account_heading'))).toBeTruthy()
      expect(c.getByText(T('ui.assistants.account.1', { maker: 'Acme' }))).toBeTruthy()
      expect(c.getByText(T('ui.assistants.account.2', { name: T(`ui.assistant.${id}.name`) }))).toBeTruthy()
      const signup = c.getByRole('link', { name: new RegExp(T('ui.assistants.account_link', { maker: 'Acme' })) })
      expect(signup.getAttribute('href')).toBe('https://signup.example.test/')
      expect(signup.getAttribute('target')).toBe('_blank')
    }
    // the retired desktop entry is gone
    expect(screen.queryByText(/coming later/i)).toBeNull()
  })

  it('the Antigravity card says it is Google Antigravity and not the Gemini app; no other card does', async () => {
    await open()
    expect(within(card('antigravity')).getByText(T('ui.assistant.antigravity.is_google'))).toBeTruthy()
    expect(T('ui.assistant.antigravity.is_google')).toBe('This is Google Antigravity, not the Gemini app.')
    expect(within(card('codex')).queryByText(T('ui.assistant.antigravity.is_google'))).toBeNull()
  })

  it('the cost line has three cases, each with the checked date and the price page link (behind Details)', async () => {
    await open()
    expect(within(card('claude_code')).getByText(T('ui.assistants.cost.paid', { plan: 'Pro' }))).toBeTruthy()
    expect(within(card('codex')).getByText(T('ui.assistants.cost.free'))).toBeTruthy()
    expect(within(card('antigravity')).getByText(T('ui.assistants.cost.unknown'))).toBeTruthy()
    openFolds()
    for (const id of ['claude_code', 'codex', 'antigravity']) {
      const c = within(card(id))
      expect(c.getByText(new RegExp(T('ui.assistants.cost.checked', { date: '2026-11-23' })))).toBeTruthy()
      const link = c.getByRole('link', { name: new RegExp(T('ui.assistants.cost.link', { maker: 'Acme' })) })
      expect(link.getAttribute('href')).toBe('https://price.example.test/')
      expect(link.getAttribute('rel')).toBe('noopener noreferrer')
    }
  })

  it('states: on this computer only when the app was found; a tool or leftover settings is not the app', async () => {
    await open()
    const cc = within(card('claude_code'))
    expect(cc.getByText(T('ui.assistants.on_computer'))).toBeTruthy()
    expect(cc.queryByRole('link', { name: /Get /i })).toBeNull()
    // codex: only a command-line tool was found
    const cx = within(card('codex'))
    expect(cx.queryByText(T('ui.assistants.on_computer'))).toBeNull()
    expect(cx.getByText(T('ui.assistants.not_yet'))).toBeTruthy()
    expect(cx.getByText(T('ui.assistants.found.cli'))).toBeTruthy()
    expect(cx.getByRole('link', { name: new RegExp(T('ui.assistants.get', { name: 'ChatGPT' })) })).toBeTruthy()
    expect(cx.getByRole('checkbox')).toBeTruthy() // still pickable
    const ag = within(card('antigravity'))
    expect(ag.getByText(T('ui.assistants.not_yet'))).toBeTruthy()
    const get = ag.getByRole('link', { name: new RegExp(T('ui.assistants.get', { name: 'Antigravity' })) })
    expect(get.getAttribute('href')).toBe('https://example.test/ag')
    expect(get.getAttribute('rel')).toBe('noopener noreferrer')
    expect(ag.queryByRole('checkbox')).toBeNull()
  })

  it('settings only is worded as leftover settings, shows Get, is not on this computer, and can still be picked', async () => {
    await open(list.map((a) => (a.id === 'claude_code' ? { ...a, found: 'settings' as const, entry: 'absent' as const } : a)))
    const c = within(card('claude_code'))
    expect(c.getByText(T('ui.assistants.found.settings'))).toBeTruthy()
    expect(c.getByText(T('ui.assistants.not_yet'))).toBeTruthy()
    expect(c.getByRole('link', { name: new RegExp(T('ui.assistants.get', { name: 'Claude' })) })).toBeTruthy()
    const box = c.getByRole('checkbox') as HTMLInputElement
    expect(box.checked).toBe(false) // never ticked by itself
    fireEvent.click(box)
    expect(box.checked).toBe(true)
  })

  it('nothing is ticked by itself except an assistant connected before', async () => {
    await open(list.map((a) => ({ ...a, installed: true, found: 'app' as const, entry: a.id === 'claude_code' ? ('ours' as const) : ('absent' as const) })))
    expect((within(card('claude_code')).getByRole('checkbox') as HTMLInputElement).checked).toBe(true)
    expect((within(card('codex')).getByRole('checkbox') as HTMLInputElement).checked).toBe(false)
    expect((within(card('antigravity')).getByRole('checkbox') as HTMLInputElement).checked).toBe(false)
  })

  it('every card is a labelled group, also one for an app that is not on the computer, and its controls can be reached', async () => {
    await open()
    for (const id of ['claude_code', 'codex', 'antigravity'] as const) {
      const g = screen.getByRole('group', { name: T(`ui.assistant.${id}.name`) })
      expect(g).toBe(card(id))
      expect(g.querySelectorAll('span > div, span > ol, span > details, span > ul, span > p').length).toBe(0)
      for (const el of g.querySelectorAll('a, button, input, summary')) expect((el as HTMLElement).tabIndex).toBeGreaterThanOrEqual(0)
    }
    expect(within(card('antigravity')).getByRole('link', { name: new RegExp(T('ui.assistants.get', { name: 'Antigravity' })) })).toBeTruthy()
  })

  it('Open starts the app through the engine, by id only; a failure is shown as plain text', async () => {
    const c = await open()
    openFolds()
    const btn = within(card('claude_code')).getByRole('button', { name: T('ui.assistants.open', { name: 'Claude' }) })
    fireEvent.click(btn)
    await act(() => vi.advanceTimersByTimeAsync(10))
    expect(c.openAssistant).toHaveBeenCalledWith('claude_code')
    expect(within(card('codex')).queryByRole('button', { name: /^Open /i })).toBeNull() // no app found: no button
    c.openAssistant.mockRejectedValue(new ApiError(409, 'test.engine.error.unreachable'))
    fireEvent.click(btn)
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
  })

  it('after Get the page looks again by itself and picks the app when it appears; it stops then', async () => {
    const c = await open()
    expect(c.getAssistants).toHaveBeenCalledTimes(1)
    fireEvent.click(within(card('antigravity')).getByRole('link', { name: new RegExp(T('ui.assistants.get', { name: 'Antigravity' })) }))
    expect(await screen.findByText(new RegExp(T('ui.assistants.watching')))).toBeTruthy()
    await act(() => vi.advanceTimersByTimeAsync(POLL_MS + 100))
    expect(c.getAssistants).toHaveBeenCalledTimes(2)
    expect(within(card('antigravity')).getByText(T('ui.assistants.not_yet'))).toBeTruthy()
    // the app arrives
    c.getAssistants.mockResolvedValue({ assistants: list.map((a) => (a.id === 'antigravity' ? { ...a, installed: true, found: 'app' as const } : a)) })
    await act(() => vi.advanceTimersByTimeAsync(POLL_MS + 100))
    expect(within(card('antigravity')).getByText(T('ui.assistants.on_computer'))).toBeTruthy()
    expect((within(card('antigravity')).getByRole('checkbox') as HTMLInputElement).checked).toBe(true)
    const calls = c.getAssistants.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(5 * POLL_MS))
    expect(c.getAssistants.mock.calls.length).toBe(calls)
  })

  it('gives up looking again after ten minutes; the button stays', async () => {
    const c = await open()
    fireEvent.click(within(card('antigravity')).getByRole('link', { name: new RegExp(T('ui.assistants.get', { name: 'Antigravity' })) }))
    await act(() => vi.advanceTimersByTimeAsync(MAX_WATCH_MS + 2 * POLL_MS))
    const calls = c.getAssistants.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(5 * POLL_MS))
    expect(c.getAssistants.mock.calls.length).toBe(calls)
    expect(screen.queryByText(new RegExp(T('ui.assistants.watching')))).toBeNull()
    expect(screen.getByRole('button', { name: T('ui.common.check_again') })).toBeTruthy()
  })

  it('does not look again before Get, nor while the tab is hidden', async () => {
    const c = await open()
    await act(() => vi.advanceTimersByTimeAsync(4 * POLL_MS))
    expect(c.getAssistants).toHaveBeenCalledTimes(1)
    fireEvent.click(within(card('antigravity')).getByRole('link', { name: new RegExp(T('ui.assistants.get', { name: 'Antigravity' })) }))
    vi.spyOn(document, 'visibilityState', 'get').mockReturnValue('hidden')
    await act(() => vi.advanceTimersByTimeAsync(4 * POLL_MS))
    expect(c.getAssistants).toHaveBeenCalledTimes(1)
  })

  it('the Check again button reads again at once', async () => {
    const c = await open()
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.check_again') }))
    await act(() => vi.advanceTimersByTimeAsync(10))
    expect(c.getAssistants).toHaveBeenCalledTimes(2)
  })

  it('the settings file path is only inside Details, and no page text mentions a terminal or a command', async () => {
    await open()
    const path = screen.getByText(T('ui.assistants.config_path', { path: '/home/u/.claude.json' }))
    expect(path.closest('details')).not.toBeNull()
    expect(within(card('claude_code')).getByText(T('ui.assistants.details'))).toBeTruthy()
    const outside = (document.querySelector('main') ?? document.body).cloneNode(true) as HTMLElement
    outside.querySelectorAll('details').forEach((d) => d.remove())
    expect(outside.textContent).not.toMatch(/\.claude\.json|config\.toml|mcp_config/)
    expect(outside.textContent?.toLowerCase()).not.toMatch(/terminal|command(?! and q)|settings file|powershell|\bcd\b/)
  })

  it('the use hints show for the picked card only', async () => {
    await open()
    expect(within(card('claude_code')).getByText(T('ui.assistant.claude_code.use'))).toBeTruthy()
    expect(within(card('codex')).queryByText(T('ui.assistant.codex.use'))).toBeNull() // foreign: not picked by default
    fireEvent.click(within(card('codex')).getByRole('checkbox'))
    expect(within(card('codex')).getByText(T('ui.assistant.codex.use'))).toBeTruthy()
    fireEvent.click(within(card('claude_code')).getByRole('checkbox'))
    expect(within(card('claude_code')).queryByText(T('ui.assistant.claude_code.use'))).toBeNull()
  })

  it('every text the page uses is in the catalogue and none says terminal or command', () => {
    const keys = Object.keys(texts).filter((k) => (k.startsWith('ui.assistants.') && k !== 'ui.assistants.config_path') || /^ui\.assistant\.[a-z_]+\.(desc|plan_note|use|restart)$/.test(k))
    expect(keys.length).toBeGreaterThan(30)
    for (const k of keys) expect(texts[k].toLowerCase(), k).not.toMatch(/terminal|command(?! and q)|settings file/)
  })

  it('needs at least one assistant picked', async () => {
    await open()
    const cc = await screen.findByRole('checkbox', { name: new RegExp(T('ui.assistant.claude_code.name')) })
    expect((cc as HTMLInputElement).checked).toBe(true)
    expect(next().disabled).toBe(false)
    fireEvent.click(cc)
    expect(next().disabled).toBe(true)
  })

  it('a foreign entry must be replaced deliberately', async () => {
    await open()
    fireEvent.click(await screen.findByRole('checkbox', { name: new RegExp(T('ui.assistant.codex.name')) }))
    expect(next().disabled).toBe(true)
    fireEvent.click(screen.getByLabelText(T('ui.assistants.replace_foreign')))
    expect(next().disabled).toBe(false)
  })

  it('says so when none of the apps is on the computer', async () => {
    await open(list.map((a) => ({ ...a, installed: false, found: undefined })))
    expect(screen.getByText(T('ui.assistants.none_installed'))).toBeTruthy()
    expect(next().disabled).toBe(true)
  })

  it('shows a load error', async () => {
    const c = fakeClient(makeState('assistants'))
    c.getAssistants.mockRejectedValue(new ApiError(500, 'test.engine.error.unreachable'))
    await renderApp(c)
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
  })
})
