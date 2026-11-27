import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError } from './client.ts'

const fetchMock = vi.fn()

beforeEach(() => {
  fetchMock.mockReset()
  vi.stubGlobal('fetch', fetchMock)
})
afterEach(() => {
  vi.unstubAllGlobals()
})

function reply(body: unknown, status = 200) {
  fetchMock.mockResolvedValueOnce(
    new Response(typeof body === 'string' ? body : JSON.stringify(body), { status }),
  )
}

function lastCall() {
  const [path, init] = fetchMock.mock.calls.at(-1) as [string, RequestInit]
  return { path, init, body: init.body === undefined ? undefined : JSON.parse(init.body as string) }
}

const emptyConnect = { assistants: [], expose: [], confirm_risky: [], replace_foreign: [], level: 'control' as const, confirm_full: false }

// Compile-time check (tsc): apply without the plan_id the user approved does not type-check.
export function applyNeedsPlanId() {
  // @ts-expect-error plan_id is required by connectApply
  return api.connectApply(emptyConnect)
}

const table: [string, () => Promise<unknown>, 'GET' | 'POST', string, unknown][] = [
  ['getCatalog', () => api.getCatalog('da'), 'GET', '/api/catalog?lang=da', undefined],
  ['getPromise', () => api.getPromise('da'), 'GET', '/api/promise?lang=da', undefined],
  ['getState', () => api.getState(), 'GET', '/api/state', undefined],
  ['setLang', () => api.setLang('da'), 'POST', '/api/lang', { lang: 'da' }],
  ['setTheme', () => api.setTheme('dark'), 'POST', '/api/theme', { theme: 'dark' }],
  ['goto', () => api.goto('check'), 'POST', '/api/goto', { step: 'check' }],
  ['discover', () => api.discover(), 'POST', '/api/find/discover', undefined],
  ['findConnect', () => api.findConnect('http://ha.local:8123'), 'POST', '/api/find/connect', { url: 'http://ha.local:8123' }],
  ['signInBegin', () => api.signInBegin(), 'POST', '/api/signin/begin', undefined],
  ['check', () => api.check(), 'POST', '/api/check', undefined],
  ['backupStart', () => api.backupStart(), 'POST', '/api/backup/start', undefined],
  ['backupStatus', () => api.backupStatus(), 'GET', '/api/backup/status', undefined],
  ['getAssistants', () => api.getAssistants(), 'GET', '/api/assistants', undefined],
  ['openAssistant', () => api.openAssistant('codex'), 'POST', '/api/assistants/open', { id: 'codex' }],
  ['assistantTried', () => api.assistantTried('codex'), 'POST', '/api/assistants/tried', { id: 'codex' }],
  ['openFolder sends no body', () => api.openFolder(), 'POST', '/api/folder/open', undefined],
  ['deleteFolder sends no body', () => api.deleteFolder(), 'POST', '/api/folder/delete', undefined],
  ['saveReport sends no body', () => api.saveReport(), 'POST', '/api/report', undefined],
  ['showReport sends no body', () => api.showReport(), 'POST', '/api/report/show', undefined],
  ['trail names the page', () => api.trail('guide'), 'POST', '/api/trail', { page: 'guide' }],
  ['getExpose', () => api.getExpose(), 'GET', '/api/expose', undefined],
  ['getMcp', () => api.getMcp(), 'GET', '/api/mcp', undefined],
  ['connectPlan', () => api.connectPlan(emptyConnect), 'POST', '/api/connect/plan', emptyConnect],
  ['connectApply with plan_id', () => api.connectApply({ ...emptyConnect, plan_id: 'abc123def4567890' }), 'POST', '/api/connect/apply', { ...emptyConnect, plan_id: 'abc123def4567890' }],
  ['getBackups', () => api.getBackups(), 'GET', '/api/backups', undefined],
  ['backupsApply', () => api.backupsApply({ automatic: true, agents: ['a'] }), 'POST', '/api/backups/apply', { automatic: true, agents: ['a'] }],
  ['backupCopy sends no body', () => api.backupCopy(), 'POST', '/api/backup/copy', undefined],
  ['kitVerify with the last four', () => api.kitVerify({ last4: '2345' }), 'POST', '/api/backups/kit/verify', { last4: '2345' }],
  ['kitWaive', () => api.kitWaive({ understood: true }), 'POST', '/api/backups/kit/waive', { understood: true }],
  ['getJournal', () => api.getJournal(), 'GET', '/api/journal', undefined],
  ['undo', () => api.undo(['j-1']), 'POST', '/api/undo', { ids: ['j-1'] }],
  ['undo everything', () => api.undo([]), 'POST', '/api/undo', { ids: [] }],
  ['quit', () => api.quit(), 'POST', '/api/quit', undefined],
]

describe('requests', () => {
  it.each(table)('%s', async (_name, run, method, path, body) => {
    reply({ marker: 1 })
    const out = await run()
    expect(out).toEqual({ marker: 1 })
    const c = lastCall()
    expect(c.path).toBe(path)
    expect(c.init.method).toBe(method)
    expect(c.init.credentials).toBe('same-origin')
    expect(c.init.cache).toBe('no-store')
    expect(c.body).toEqual(body)
    if (body !== undefined) {
      expect(c.init.headers).toEqual({ 'Content-Type': 'application/json' })
    } else {
      // No body and no Content-Type: the server refuses a body on a route that takes none.
      expect(c.init.body).toBeUndefined()
      expect(c.init.headers).toBeUndefined()
    }
  })

  it('every POST sends a body exactly when the server route reads one (bodyRoutes in internal/server/api.go)', () => {
    const bodyRoutes = new Set(['/api/lang', '/api/theme', '/api/goto', '/api/find/connect', '/api/connect/plan', '/api/connect/apply', '/api/backups/apply', '/api/backups/kit/verify', '/api/backups/kit/waive', '/api/undo', '/api/assistants/open', '/api/assistants/tried', '/api/trail'])
    for (const [name, , method, path, body] of table) {
      if (method !== 'POST') continue
      expect([name, body !== undefined]).toEqual([name, bodyRoutes.has(path)])
    }
  })

  it('encodes the language in the catalog query', async () => {
    reply({})
    await api.getCatalog('a&b')
    expect(lastCall().path).toBe('/api/catalog?lang=a%26b')
  })
})

describe('errors', () => {
  it('throws ApiError with the error shape', async () => {
    reply({ error: 'error.not_admin', detail: 'GET /x: 403' }, 403)
    const err = await api.getState().catch((e: unknown) => e)
    expect(err).toBeInstanceOf(ApiError)
    expect(err).toMatchObject({ status: 403, error: 'error.not_admin', detail: 'GET /x: 403' })
  })

  it('detail is optional', async () => {
    reply({ error: 'error.bad' }, 400)
    const err = (await api.check().catch((e: unknown) => e)) as ApiError
    expect(err.error).toBe('error.bad')
    expect(err.detail).toBeUndefined()
  })

  it.each([
    ['plain text', 'boom'],
    ['JSON of the wrong shape', '{"message":"x"}'],
    ['a non-string error', '{"error":5}'],
    ['empty body', ''],
  ])('uses error.unknown for %s', async (_n, body) => {
    reply(body, 500)
    const err = (await api.getState().catch((e: unknown) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(500)
    expect(err.error).toBe('error.unknown')
  })

  it('a 200 that is not JSON is error.unknown', async () => {
    reply('<html>', 200)
    const err = (await api.getState().catch((e: unknown) => e)) as ApiError
    expect(err.error).toBe('error.unknown')
  })

  it('network failure is status 0, error.network', async () => {
    fetchMock.mockRejectedValueOnce(new TypeError('Failed to fetch'))
    const err = (await api.getState().catch((e: unknown) => e)) as ApiError
    expect(err).toBeInstanceOf(ApiError)
    expect(err.status).toBe(0)
    expect(err.error).toBe('error.network')
  })
})

class FakeEventSource {
  static last: FakeEventSource
  url: string
  closed = false
  listeners = new Map<string, ((ev: Event) => void)[]>()
  constructor(url: string) {
    this.url = url
    FakeEventSource.last = this
  }
  addEventListener(name: string, fn: (ev: Event) => void) {
    this.listeners.set(name, [...(this.listeners.get(name) ?? []), fn])
  }
  close() {
    this.closed = true
  }
  emit(name: string, data?: string) {
    const ev = data === undefined ? new Event(name) : new MessageEvent(name, { data })
    this.listeners.get(name)?.forEach((fn) => fn(ev))
  }
}

describe('events', () => {
  beforeEach(() => {
    vi.stubGlobal('EventSource', FakeEventSource)
  })

  it('dispatches by event name and closes', () => {
    const state = vi.fn()
    const backup = vi.fn()
    const connect = vi.fn()
    const error = vi.fn()
    const close = api.events({ state, backup, connect, error })
    const es = FakeEventSource.last
    expect(es.url).toBe('/api/events')

    es.emit('state', '{"lang":"en"}')
    es.emit('backup', '{"state":"running"}')
    es.emit('connect', '{"index":1}')
    expect(state).toHaveBeenCalledExactlyOnceWith({ lang: 'en' })
    expect(backup).toHaveBeenCalledExactlyOnceWith({ state: 'running' })
    expect(connect).toHaveBeenCalledExactlyOnceWith({ index: 1 })
    expect(error).not.toHaveBeenCalled()

    es.emit('error')
    expect(error).toHaveBeenCalledExactlyOnceWith({ kind: 'stream' })

    expect(es.closed).toBe(false)
    close()
    expect(es.closed).toBe(true)
  })

  it('works with only some handlers and survives bad data', () => {
    const error = vi.fn()
    api.events({ error })
    const es = FakeEventSource.last
    es.emit('state', '{}')
    expect(error).not.toHaveBeenCalled()

    const state = vi.fn()
    api.events({ state, error })
    FakeEventSource.last.emit('state', 'not json')
    expect(state).not.toHaveBeenCalled()
    expect(error).toHaveBeenCalledExactlyOnceWith({ kind: 'payload' })
  })
})
