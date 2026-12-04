// Test fixtures: the real English step and UI texts plus invented engine keys,
// a state factory and a fake ApiClient whose events tests can fire.
import { vi } from 'vitest'
import steps from '../../../catalog/locales/en/steps.json'
import promise from '../../../catalog/locales/en/promise.json'
import ui from '../../../catalog/locales/en/ui.json'
import ideasData from '../../../catalog/ideas.json'
import installWaysData from '../../../catalog/installways.json'
import { ApiError, type ApiClient, type EventHandlers } from '../api/client.ts'
import { STEP_IDS, type Assistant, type Catalog, type Idea, type InstallView, type InstallWay, type InstallWayId, type PromiseView, type State, type StepId, type StepStatus, type Theme } from '../api/types.ts'
import { format } from '../i18n.ts'

// Stand-ins for texts the engine owns (catalog/locales/en/engine.json).
const engine: Record<string, string> = {
  'test.engine.change.token': 'Make token {name}',
  'test.engine.change.mcp': 'Turn on MCP',
  'test.engine.change.expose': 'Share {count}',
  'test.engine.change.file': 'Write {assistant} file',
  'test.engine.journal.token': 'Made token {name}',
  'test.engine.problem.not_admin': 'Not an admin',
  'test.engine.problem.container': 'Container note',
  'test.engine.error.unreachable': 'No answer from that address',
  'test.engine.error.write': 'File could not be written',
  'test.engine.error.verify': 'Token refused',
  'test.engine.stage.home': 'Saving home',
  'test.engine.backup_failed': 'Backup broke',
  'test.engine.copy_no_space': 'Not enough room: {need} needed, {free} free',
  'test.engine.undo.other_host': 'Belongs to {address}; sign in there',
  'engine.undo_other_host': 'This belongs to another Home Assistant ({address}). Sign in there to undo it.',
  'test.engine.note.previous': 'Your earlier entry, with its token, is saved in {previous_file}',
  'test.engine.note.own': 'Home Assistant has its own file called {skipped}; it was not copied',
  'test.engine.error.not_reachable': 'Step not reachable',
  'test.engine.plan_changed_unused': 'x',
  // The engine's real install keys, with stand-in texts.
  'engine.imager_missing': 'Imager not found',
  'engine.imager_running': 'Imager is open, close it',
  'engine.imager_declined': 'You said no to the question',
  'engine.imager_list_failed': 'List could not be fetched',
  'engine.imager_list_empty': 'List is empty',
  'engine.imager_start_failed': 'Imager could not be started',
  'test.engine.change.ssh_key': 'Make a login key {path}',
  'test.engine.change.ssh_app': 'Install the SSH app',
  'test.engine.change.ssh_login': 'Log in over SSH',
  'test.engine.change.profile': 'Edit profile {path}',
  'test.engine.change.workdir': 'Copy config to {folder}',
  'test.engine.error.ssh_app': 'The SSH app did not start',
  'test.engine.journal.workdir': 'Copied config to {folder}',
}

export const texts: Record<string, string> = { ...steps, ...ui, ...promise, ...engine }

/** Look a text up in the fixture, as the UI would show it. */
export function T(key: string, params?: Record<string, string | number>): string {
  const v = texts[key]
  if (v === undefined) throw new Error(`fixture has no text ${key}`)
  return format(v, params)
}

/** The real ideas of catalog/ideas.json as the server sends them for English (the neutral ones). */
export const IDEAS: Idea[] = (ideasData as { id: string; group: string; text_key: string; needs_key: string; needs_full: boolean; langs?: string[] }[])
  .filter((i) => !i.langs)
  .map((i) => ({ id: i.id, group: i.group, text: i.text_key, needs: i.needs_key, needs_full: i.needs_full }))

/** The real ways of catalog/installways.json, as the server sends them. */
export const INSTALL_WAYS: InstallWay[] = (installWaysData as { ways: InstallWay[] }).ways

/** What the engine sends for the install step: the place (way, page) and the resolved links. */
export function makeInstallView(over: Partial<InstallView> & { system?: string } = {}): InstallView {
  return {
    imager: { installed: true, running: false, download_url: 'https://dl.test/imager.exe', page_url: 'https://pi.test/software' },
    found: [],
    way: '',
    page: 0,
    // The system the engine runs on (windows, darwin, linux), as the Go runtime says.
    system: 'windows',
    links: {
      installer_download: 'https://plainhome.fyi/go/home-assistant-installer/windows',
      installer_releases: 'https://github.com/home-assistant/installer/releases',
      secure_boot_guide: 'https://plainhome.fyi/guides/secure-boot/',
      ha_install_guide: 'https://www.home-assistant.io/installation/',
    },
    ...over,
  } as InstallView
}

export function makeCatalog(lang = 'en', extra: Record<string, string> = {}, shell = 'browser'): Catalog {
  return {
    lang,
    languages: [
      { code: 'en', name: 'English', reviewed: true },
      { code: 'da', name: 'Dansk', reviewed: false },
    ],
    steps: STEP_IDS.map((id) => ({ id, title: `step.${id}.title` })),
    texts: { ...texts, ...extra },
    version: '0.3.0-test',
    origin: 'https://github.com/PlainHome/ai-connector',
    shell,
    ideas: IDEAS,
    install_ways: INSTALL_WAYS,
  }
}

/** An assistant as the engine reports it, with the catalogue data filled in; override what a test cares about. */
export function makeAssistant(over: Partial<Assistant> & Pick<Assistant, 'id'>): Assistant {
  return {
    installed: false,
    supported: true,
    entry: 'absent',
    download_url: 'https://dl.example.test/app',
    app_name: 'App',
    maker: 'Maker',
    description_key: `ui.assistant.${over.id}.desc`,
    sign_up_url: 'https://signup.example.test/',
    price_url: 'https://price.example.test/',
    plan: { need: 'free', checked: '2026-11-23', note_key: `ui.assistant.${over.id}.plan_note` },
    ...over,
  }
}

/** The lists of what the program sends and stores, as the engine reports them (a small but complete sample). */
export function makePromise(over: Partial<PromiseView> = {}): PromiseView {
  return {
    system: 'windows',
    destinations: [
      { id: 'home_assistant', hosts: [] },
      { id: 'ha_image_list', hosts: ['version.home-assistant.io:443'] },
      { id: 'window_web_view', hosts: [] },
    ],
    links: [{ id: 'assistant_makers', hosts: ['claude.com'] }],
    handed_over: [{ id: 'browser', hosts: [] }],
    files: [
      { id: 'state', group: 'program', secret: 'no', paths: ['C:\\Users\\anne\\AppData\\Local\\plainhome-ai-connector\\state.json'] },
      { id: 'webview_data', group: 'program', secret: 'maybe', paths: [] },
      { id: 'assistant_settings', group: 'change', secret: 'ha_access', paths: ['C:\\Users\\anne\\.claude.json'] },
    ],
    asks: [{ id: 'safety_backup', level: 'control' }, { id: 'ssh_app', level: 'full' }],
    kept: [{ id: 'language_flag', store: 'local_storage', names: ['plainhome-ai-connector.lang-chosen'] }, { id: 'clipboard', store: 'clipboard', names: [] }],
    outside: ['web_view', 'system'],
    window: {
      backend: 'webview2', maker: 'Microsoft', date: '2026-11-23', status: 'measured',
      items: [{ id: 'config_service', host: 'config.edge.skype.com', what: 'One request at start.', result: 'Seen once.' }],
    },
    log_file: 'C:\\Users\\anne\\AppData\\Local\\plainhome-ai-connector\\plainhome-ai-connector.log',
    ...over,
  }
}

export const BASE = 'http://ha.test:8123'
export const LINKS: Record<string, string> = Object.fromEntries(
  ['profile_security', 'integrations', 'add_mcp_server', 'add_onedrive', 'add_google_drive', 'expose', 'backup_settings', 'backup_overview', 'updates'].map(
    (n) => [n, `${BASE}/link/${n}`],
  ),
)

export const FACTS_OS = { version: '2026.11.2', installation_type: 'Home Assistant OS', is_admin: true, user_name: 'Maja', location_name: 'Home', has_supervisor: true }

export function makeState(current: StepId, over: Partial<State> = {}): State {
  const i = STEP_IDS.indexOf(current)
  const statuses = Object.fromEntries(STEP_IDS.map((s, j) => [s, (j < i ? 'done' : j === i ? 'active' : 'todo') as StepStatus])) as Record<StepId, StepStatus>
  return {
    lang: 'en',
    theme: 'system',
    current,
    steps: statuses,
    base_url: i > STEP_IDS.indexOf('find') ? BASE : undefined,
    signed_in: i > STEP_IDS.indexOf('signin'),
    links: i > STEP_IDS.indexOf('find') ? LINKS : {},
    discovery_enabled: true,
    // The engine's list of steps that can be opened now: each test says it (default: none).
    can_visit: [],
    ...over,
  }
}

const UI_STEPS: StepId[] = ['welcome', 'install', 'assistants', 'access']
const finished = (s: StepStatus) => s === 'done' || s === 'skipped'

/** goto as the engine does it: leaving a UI-only step forward marks it done;
 *  any target needs every earlier step done or skipped, else 409. */
export function strictGoto(get: () => State, set: (s: State) => void) {
  return async (step: StepId) => {
    const cur = get()
    const steps = { ...cur.steps }
    const i = STEP_IDS.indexOf(step)
    // As the engine: leaving Welcome for Find marks the optional install step skipped.
    if (cur.current === 'welcome' && step === 'find' && !finished(steps.install)) steps.install = 'skipped'
    if (UI_STEPS.includes(cur.current) && i > STEP_IDS.indexOf(cur.current)) steps[cur.current] = 'done'
    const ok = STEP_IDS.slice(0, i).every((p) => finished(steps[p]))
    set({ ...cur, steps })
    if (!ok) throw new ApiError(409, 'test.engine.error.not_reachable')
    const next = { ...cur, steps: { ...steps, [step]: finished(steps[step]) ? steps[step] : 'active' }, current: step }
    set(next)
    return next
  }
}

export type FakeClient = { [K in keyof ApiClient]: ReturnType<typeof vi.fn> } & {
  /** The fake engine's state; tests change step statuses through it. */
  engine: { get: () => State; setStep: (step: StepId, status: StepStatus) => void }
  emit: { state: (v: State) => void; backup: (v: never) => void; connect: (v: never) => void; error: () => void }
}

export function fakeClient(state: State, over: Partial<Record<keyof ApiClient, unknown>> = {}, opts: { strict?: boolean } = {}): FakeClient & ApiClient {
  const handlers: EventHandlers[] = []
  let current = state
  const get = () => current
  const set = (s: State) => (current = s)
  const c = {
    getCatalog: vi.fn(async (lang: string) => makeCatalog(lang)),
    getPromise: vi.fn(async () => makePromise()),
    getState: vi.fn(async () => current),
    setLang: vi.fn(async (lang: string) => (current = { ...current, lang })),
    setTheme: vi.fn(async (theme: Theme) => (current = { ...current, theme })),
    getInstall: vi.fn(async () => makeInstallView()),
    // The fake engine keeps the place the wizard asks it to keep and echoes it.
    installPlace: vi.fn(async (way: InstallWayId | '', page: number) => makeInstallView({ way, page })),
    installOpen: vi.fn(),
    installWatch: vi.fn(async () => ({ imager: { installed: true, running: false, download_url: '', page_url: '' }, found: [] })),
    goto: vi.fn(opts.strict ? strictGoto(get, set) : async (step: StepId) => (current = makeState(step))),
    discover: vi.fn(async () => ({ instances: [] })),
    // eslint-disable-next-line @typescript-eslint/no-unused-vars -- the second argument is typed so that calls can be asserted
    findConnect: vi.fn(async (url: string, _found?: boolean) => ({ base_url: url, onboarded: true })),
    signInBegin: vi.fn(async () => ({ authorize_url: `${BASE}/auth/authorize?x=1` })),
    check: vi.fn(),
    backupStart: vi.fn(async () => ({ state: 'running' })),
    backupStatus: vi.fn(async () => ({ state: 'idle' })),
    backupCopy: vi.fn(async () => ({ state: 'done', copy: { state: 'running', folder: '/home/u/Downloads' } })),
    getAssistants: vi.fn(async () => ({ assistants: [] })),
    openAssistant: vi.fn(async () => ({ assistants: [] })),
    assistantTried: vi.fn(async () => ({ entries: [] })),
    openFolder: vi.fn(async () => ({ ok: true })),
    deleteFolder: vi.fn(async () => ({ ok: true })),
    saveReport: vi.fn(async () => ({ path: '/home/u/Downloads/plainhome-ai-connector-report-2026-11-23-2200.txt', folder: '/home/u/Downloads' })),
    showReport: vi.fn(async () => ({ ok: true })),
    trail: vi.fn(async () => ({ ok: true })),
    getExpose: vi.fn(async () => ({ shared: [], rooms: [], other: [], locks: { devices: [], loose: [] } })),
    getMcp: vi.fn(async () => ({ entry: 'absent', scope: 'unknown' })),
    connectPlan: vi.fn(async () => ({ changes: [] })),
    connectApply: vi.fn(),
    getBackups: vi.fn(),
    backupsApply: vi.fn(),
    kitVerify: vi.fn(async () => ({ ok: true })),
    kitWaive: vi.fn(async () => ({ ok: true })),
    getJournal: vi.fn(async () => ({ entries: [] })),
    undo: vi.fn(async () => ({ results: [] })),
    quit: vi.fn(async () => ({})),
    events: vi.fn((h: EventHandlers) => {
      handlers.push(h)
      return () => handlers.splice(handlers.indexOf(h), 1)
    }),
    engine: { get, setStep: (step: StepId, status: StepStatus) => (current = { ...current, steps: { ...current.steps, [step]: status } }) },
    emit: {
      state: (v: State) => handlers.forEach((h) => h.state?.(v)),
      backup: (v: never) => handlers.forEach((h) => h.backup?.(v)),
      connect: (v: never) => handlers.forEach((h) => h.connect?.(v)),
      error: () => handlers.forEach((h) => (h.error as (() => void) | undefined)?.()),
    },
    ...over,
  }
  return c as unknown as FakeClient & ApiClient
}
