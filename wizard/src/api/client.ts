// Typed client for the engine's API (see types.ts). No user-facing text here:
// errors carry text keys that the UI looks up in Catalog.texts.
import type {
  Theme,
  AssistantId,
  AssistantsResponse,
  BackupStatus,
  BackupsApplyRequest,
  BackupsView,
  Catalog,
  CheckResult,
  ConnectEvent,
  ConnectApplyRequest,
  ConnectPlanRequest,
  ConnectResult,
  DiscoverResponse,
  ExposeView,
  FindConnectResponse,
  InstallView,
  InstallWayId,
  JournalResponse,
  OKResponse,
  ReportResult,
  KitVerifyRequest,
  KitVerifyResult,
  KitWaiveRequest,
  McpView,
  PlanResponse,
  PromiseView,
  SignInBeginResponse,
  State,
  StepId,
  UndoResponse,
} from './types.ts'

/** Thrown for every failed call. `error` is a text key. */
export class ApiError extends Error {
  status: number
  error: string
  detail?: string
  /** Fills the placeholders of the text for `error` (for example the id of a step). */
  params?: Record<string, string>
  /** The call that failed, like "POST /api/goto" (for the details copied for a helper). */
  route?: string

  constructor(status: number, error: string, detail?: string, params?: Record<string, string>) {
    super(error)
    this.name = 'ApiError'
    this.status = status
    this.error = error
    this.detail = detail
    this.params = params
  }
}

export interface EventHandlers {
  state?: (s: State) => void
  backup?: (b: BackupStatus) => void
  connect?: (e: ConnectEvent) => void
  /**
   * `stream`: the connection broke (EventSource reconnects by itself).
   * `payload`: an event arrived whose data was not valid JSON; it was dropped.
   */
  error?: (e: { kind: 'stream' | 'payload' }) => void
}

export interface ApiClient {
  getCatalog(lang: string): Promise<Catalog>
  /** The lists of what the program sends and saves, for this computer. Reads only. */
  getPromise(lang: string): Promise<PromiseView>
  getState(): Promise<State>
  setLang(lang: string): Promise<State>
  setTheme(theme: Theme): Promise<State>
  goto(step: StepId): Promise<State>
  getInstall(): Promise<InstallView>
  /** Starts Raspberry Pi Imager with the program's list. */
  installOpen(): Promise<InstallView>
  /** Keeps where the person is in the install pages ('' and 0 clear it). */
  installPlace(way: InstallWayId | '', page: number): Promise<InstallView>
  /** One round of looking for a new Home Assistant. */
  installWatch(): Promise<InstallView>
  discover(): Promise<DiscoverResponse>
  /** found: true when the person picked the address from the search list, false when they typed it. */
  findConnect(url: string, found?: boolean): Promise<FindConnectResponse>
  signInBegin(): Promise<SignInBeginResponse>
  check(): Promise<CheckResult>
  backupStart(): Promise<BackupStatus>
  backupStatus(): Promise<BackupStatus>
  /** Starts saving a copy of the safety backup on this computer. */
  backupCopy(): Promise<BackupStatus>
  getAssistants(): Promise<AssistantsResponse>
  /** Starts the desktop app of one assistant; the id only selects a fixed target. */
  openAssistant(id: AssistantId): Promise<AssistantsResponse>
  /** Notes that the person tried this assistant and it worked (a record of what they did). */
  assistantTried(id: AssistantId): Promise<JournalResponse>
  /** Shows the working folder the program made in the computer's file manager; nothing travels but the call. */
  openFolder(): Promise<OKResponse>
  /** Deletes the working folder the program made, when the person asked; the engine decides what that is. */
  deleteFolder(): Promise<OKResponse>
  /** Saves one text file for a helper in the Downloads folder; the person pressed the button. */
  saveReport(): Promise<ReportResult>
  /** Shows the folder of the report that was just saved in the computer's file manager. */
  showReport(): Promise<OKResponse>
  /** Tells the program which page is shown, for its log; nothing else travels. */
  trail(page: string): Promise<OKResponse>
  getExpose(): Promise<ExposeView>
  getMcp(): Promise<McpView>
  connectPlan(req: ConnectPlanRequest): Promise<PlanResponse>
  /** Needs the plan_id of the plan the user approved. */
  connectApply(req: ConnectApplyRequest): Promise<ConnectResult>
  getBackups(): Promise<BackupsView>
  backupsApply(req: BackupsApplyRequest): Promise<BackupsView>
  /** Proves the person has the encryption key; the program answers only yes or no. */
  kitVerify(req: KitVerifyRequest): Promise<KitVerifyResult>
  /** Go on without proving the kit; the engine records it. */
  kitWaive(req: KitWaiveRequest): Promise<KitVerifyResult>
  getJournal(): Promise<JournalResponse>
  /** An empty list undoes everything. */
  undo(ids: string[]): Promise<UndoResponse>
  quit(): Promise<Record<string, never>>
  /** Subscribe to /api/events; returns a function that closes the stream. */
  events(handlers: EventHandlers): () => void
}

function stringMap(v: unknown): Record<string, string> | undefined {
  if (!v || typeof v !== 'object') return undefined
  const out: Record<string, string> = {}
  for (const [k, x] of Object.entries(v)) if (typeof x === 'string') out[k] = x
  return Object.keys(out).length ? out : undefined
}

function errorFrom(status: number, text: string): ApiError {
  try {
    const body: unknown = JSON.parse(text)
    if (body && typeof body === 'object' && typeof (body as { error?: unknown }).error === 'string') {
      const b = body as { error: string; detail?: unknown; params?: unknown }
      return new ApiError(status, b.error, typeof b.detail === 'string' ? b.detail : undefined, stringMap(b.params))
    }
  } catch {
    // not JSON: fall through
  }
  return new ApiError(status, 'error.unknown')
}

async function call<T>(method: 'GET' | 'POST', path: string, body?: unknown): Promise<T> {
  const init: RequestInit = { method, credentials: 'same-origin', cache: 'no-store' }
  // A POST without a body sends none (Content-Length: 0): the server refuses a
  // body on a route that takes none.
  if (method === 'POST' && body !== undefined) {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = JSON.stringify(body)
  }
  let res: Response
  try {
    res = await fetch(path, init)
  } catch {
    throw new ApiError(0, 'error.network')
  }
  let text: string
  try {
    text = await res.text()
  } catch {
    throw new ApiError(0, 'error.network')
  }
  if (!res.ok) {
    const err = errorFrom(res.status, text)
    err.route = `${method} ${path.split('?')[0]}`
    throw err
  }
  try {
    return JSON.parse(text) as T
  } catch {
    throw new ApiError(res.status, 'error.unknown')
  }
}

const get = <T>(path: string) => call<T>('GET', path)
const post = <T>(path: string, body?: unknown) => call<T>('POST', path, body)

export const api: ApiClient = {
  getCatalog: (lang) => get(`/api/catalog?lang=${encodeURIComponent(lang)}`),
  getPromise: (lang) => get(`/api/promise?lang=${encodeURIComponent(lang)}`),
  getState: () => get('/api/state'),
  setLang: (lang) => post('/api/lang', { lang }),
  setTheme: (theme) => post('/api/theme', { theme }),
  goto: (step) => post('/api/goto', { step }),
  getInstall: () => get('/api/install'),
  installOpen: () => post('/api/install/open'),
  installPlace: (way, page) => post('/api/install/place', { way, page }),
  installWatch: () => post('/api/install/watch'),
  discover: () => post('/api/find/discover'),
  findConnect: (url, found) => post('/api/find/connect', found === undefined ? { url } : { url, found }),
  signInBegin: () => post('/api/signin/begin'),
  check: () => post('/api/check'),
  backupStart: () => post('/api/backup/start'),
  backupStatus: () => get('/api/backup/status'),
  backupCopy: () => post('/api/backup/copy'),
  getAssistants: () => get('/api/assistants'),
  openAssistant: (id) => post('/api/assistants/open', { id }),
  assistantTried: (id) => post('/api/assistants/tried', { id }),
  openFolder: () => post('/api/folder/open'),
  deleteFolder: () => post('/api/folder/delete'),
  saveReport: () => post('/api/report'),
  showReport: () => post('/api/report/show'),
  trail: (page) => post('/api/trail', { page }),
  getExpose: () => get('/api/expose'),
  getMcp: () => get('/api/mcp'),
  connectPlan: (req) => post('/api/connect/plan', req),
  connectApply: (req) => post('/api/connect/apply', req),
  getBackups: () => get('/api/backups'),
  backupsApply: (req) => post('/api/backups/apply', req),
  kitVerify: (req) => post('/api/backups/kit/verify', req),
  kitWaive: (req) => post('/api/backups/kit/waive', req),
  getJournal: () => get('/api/journal'),
  undo: (ids) => post('/api/undo', { ids }),
  quit: () => post('/api/quit'),
  events: (handlers) => {
    const es = new EventSource('/api/events')
    const on = <T>(name: string, fn?: (v: T) => void) => {
      if (!fn) return
      es.addEventListener(name, (ev) => {
        let v: T
        try {
          v = JSON.parse((ev as MessageEvent<string>).data) as T
        } catch {
          handlers.error?.({ kind: 'payload' })
          return
        }
        fn(v)
      })
    }
    on<State>('state', handlers.state)
    on<BackupStatus>('backup', handlers.backup)
    on<ConnectEvent>('connect', handlers.connect)
    if (handlers.error) es.addEventListener('error', () => handlers.error?.({ kind: 'stream' }))
    return () => es.close()
  },
}
