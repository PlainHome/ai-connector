// Development-only mock of the engine API (vite --mode mock). It serves the
// contract's endpoints with a believable house so every step can be seen.
// Never part of the production build.
import { readdirSync, readFileSync } from 'node:fs'
import type { IncomingMessage, ServerResponse } from 'node:http'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import type { Plugin } from 'vite'

type Json = Record<string, unknown>
const here = dirname(fileURLToPath(import.meta.url))
const catalogDir = join(here, '..', '..', 'catalog')
const STEPS = ['welcome', 'install', 'find', 'signin', 'check', 'backup', 'assistants', 'access', 'connect', 'backups', 'done'] as const
type Step = (typeof STEPS)[number]

function texts(): Record<string, string> {
  const out: Record<string, string> = {}
  const dir = join(catalogDir, 'locales', 'en')
  for (const f of readdirSync(dir)) if (f.endsWith('.json')) Object.assign(out, JSON.parse(readFileSync(join(dir, f), 'utf8')))
  const stub = JSON.parse(readFileSync(join(here, 'engine-texts.json'), 'utf8')) as Record<string, string>
  for (const [k, v] of Object.entries(stub)) if (!(k in out)) out[k] = v
  return out
}

/** All of catalog/ideas.json, as the server sends it (an idea with a language list only for those languages). */
function ideas(lang: string) {
  const all = JSON.parse(readFileSync(join(catalogDir, 'ideas.json'), 'utf8')) as { id: string; group: string; text_key: string; needs_key: string; needs_full: boolean; langs?: string[] }[]
  return all.filter((i) => !i.langs || i.langs.includes(lang)).map((i) => ({ id: i.id, group: i.group, text: i.text_key, needs: i.needs_key, needs_full: i.needs_full }))
}

const danish: Record<string, string> = {
  'step.welcome.title': 'Velkommen', 'step.install.title': 'Installer Home Assistant', 'step.find.title': 'Find Home Assistant', 'step.signin.title': 'Log ind',
  'step.check.title': 'Tjek', 'step.backup.title': 'Sikkerhedskopi', 'step.assistants.title': 'Vælg AI-assistent',
  'step.access.title': 'Vælg adgang', 'step.connect.title': 'Forbind', 'step.backups.title': 'Automatisk backup', 'step.done.title': 'Færdig',
  'welcome.heading': 'Forbind din AI-assistent med Home Assistant', 'welcome.start': 'Start', 'ui.common.next': 'Fortsæt', 'ui.common.back': 'Tilbage',
}

const BASE = 'http://homeassistant.local:8123'
const links = Object.fromEntries(
  Object.entries({
    profile_security: '/profile/security', integrations: '/config/integrations/dashboard',
    add_mcp_server: '/config/integrations/dashboard/add?domain=mcp_server', add_onedrive: '/config/integrations/dashboard/add?domain=onedrive',
    add_google_drive: '/config/integrations/dashboard/add?domain=google_drive', expose: '/config/voice-assistants/expose',
    backup_settings: '/config/backup/settings', backup_overview: '/config/backup/overview', updates: '/config/updates',
  }).map(([k, v]) => [k, BASE + v]),
)

type Ent = { entity_id: string; name: string; domain: string; kind: string; device?: string; exposed: boolean; preselected: boolean; diagnostic?: boolean; risky?: boolean }
const KINDS: Record<string, string> = { sensor: 'read', binary_sensor: 'read', light: 'onoff', switch: 'onoff', cover: 'openclose', lock: 'unlock', alarm_control_panel: 'alarm', climate: 'adjust' }
const RISKY = new Set(['lock', 'alarm_control_panel', 'cover', 'switch', 'climate'])
const ent = (id: string, name: string, o: { exposed?: boolean; pre?: boolean; device?: string; diag?: boolean } = {}): Ent => {
  const domain = id.split('.')[0]
  return { entity_id: id, name, domain, kind: KINDS[domain] ?? 'adjust', exposed: !!o.exposed, preselected: !!o.pre, ...(o.device ? { device: o.device } : {}), ...(o.diag ? { diagnostic: true } : {}), ...(RISKY.has(domain) ? { risky: true } : {}) }
}
const dev = (id: string, name: string, entities: Ent[], more: Ent[] = []) => ({ id, name, entities, more })
const exposeView = {
  shared: [ent('light.kitchen', 'Kitchen ceiling', { exposed: true }), ent('climate.thermostat', 'Living room thermostat', { exposed: true })],
  rooms: [
    { id: 'living', name: 'Living room', devices: [
      dev('d_lamp', 'Living room lamp', [ent('light.living_room', 'Living room lamp', { pre: true, device: 'Living room lamp' })]),
      dev('d_thermo', 'Living room sensor', [ent('sensor.living_temp', 'Living room temperature', { pre: true, device: 'Living room sensor' })], [ent('sensor.living_signal', 'Living room sensor signal', { diag: true, device: 'Living room sensor' })]),
    ] },
    { id: 'bedroom', name: 'Bedroom', devices: [
      dev('d_bed', 'Bedroom sensor', [ent('sensor.bedroom_temp', 'Bedroom temperature', { pre: true, device: 'Bedroom sensor' }), ent('light.bedroom', 'Bedroom', { pre: true })], [ent('sensor.bedroom_battery', 'Bedroom sensor battery', { diag: true, device: 'Bedroom sensor' })]),
    ] },
    { id: 'kitchen', name: 'Kitchen', devices: [
      dev('d_freezer', 'Freezer', [ent('switch.freezer', 'Freezer plug', { device: 'Freezer' }), ent('sensor.freezer_temp', 'Freezer temperature', { pre: true, device: 'Freezer' })]),
      dev('d_coffee', 'Coffee machine', [ent('switch.coffee', 'Coffee machine', { device: 'Coffee machine' })]),
    ] },
    { id: '', name: '', devices: [
      dev('d_titan', 'Titan', [ent('sensor.titan_cpu', 'Titan CPU', { device: 'Titan' }), ent('sensor.titan_ram', 'Titan memory', { device: 'Titan' })], [ent('sensor.titan_uptime', 'Titan uptime', { diag: true, device: 'Titan' })]),
    ] },
  ],
  other: [
    { domain: 'light', risky: false, entities: [ent('light.hallway', 'Hallway', { pre: true }), ent('light.garden', 'Garden lights', { pre: true })] },
    { domain: 'sensor', risky: false, entities: [ent('sensor.outdoor_temp', 'Outdoor temperature', { pre: true }), ent('sensor.humidity', 'Bathroom humidity', { pre: true }), ent('sensor.power', 'House power use', { pre: true })] },
    { domain: 'binary_sensor', risky: false, entities: [ent('binary_sensor.front_door', 'Front door open', { pre: true }), ent('binary_sensor.motion_hall', 'Hallway motion', { pre: true })] },
    { domain: 'cover', risky: true, entities: [ent('cover.garage', 'Garage door')] },
  ],
  locks: {
    devices: [dev('d_door', 'Aqara door lock', [ent('lock.front_door', 'Front door', { device: 'Aqara door lock' }), ent('sensor.front_actuator', 'Actuator', { device: 'Aqara door lock' })], [ent('sensor.front_lock_battery', 'Door lock battery', { diag: true, device: 'Aqara door lock' })])],
    loose: [ent('lock.back_door', 'Back door')],
  },
}
const exposeAll: Ent[] = [
  ...exposeView.shared,
  ...exposeView.rooms.flatMap((r) => r.devices.flatMap((d) => [...d.entities, ...d.more])),
  ...exposeView.other.flatMap((g) => g.entities),
  ...exposeView.locks.devices.flatMap((d) => [...d.entities, ...d.more]),
  ...exposeView.locks.loose,
]

const assistantNames: Record<string, string> = { claude_code: 'Claude', antigravity: 'Antigravity', codex: 'ChatGPT' }

interface Mock {
  current: Step
  steps: Record<Step, string>
  lang: string
  signed_in: boolean
  base_url?: string
  variant: 'ok' | 'fail'
  backup: Json
  backups: { automatic: boolean; schedule?: string; locations?: unknown[]; where?: string; agents: { id: string; name: string; selected: boolean }[]; emergency_kit_needed: boolean }
  backupsReads: number
  journal: Json[]
}

function fresh(): Mock {
  return {
    current: 'welcome',
    steps: Object.fromEntries(STEPS.map((s) => [s, 'todo'])) as Record<Step, string>,
    lang: 'en', signed_in: false, variant: 'ok', backup: { state: 'idle' },
    backups: { automatic: false, agents: [{ id: 'backup.local', name: 'This system', selected: true }], emergency_kit_needed: false },
    backupsReads: 0, journal: [],
  }
}

export function mockApi(): Plugin {
  let m = fresh()
  const listeners = new Set<ServerResponse>()
  const emit = (event: string, data: unknown) => {
    for (const r of listeners) r.write(`event: ${event}\ndata: ${JSON.stringify(data)}\n\n`)
  }
  const state = () => ({
    lang: m.lang, current: m.current, steps: { ...m.steps, [m.current]: m.steps[m.current] === 'todo' ? 'active' : m.steps[m.current] },
    can_visit: STEPS.filter((s) => m.steps[s] === 'done' || m.steps[s] === 'skipped' || s === m.current),
    base_url: m.base_url, signed_in: m.signed_in, links: m.base_url ? links : {}, discovery_enabled: true,
    facts: m.signed_in ? { version: '2026.11.2', installation_type: 'Home Assistant OS', is_admin: m.variant === 'ok', user_name: 'Maja', location_name: 'Home', has_supervisor: true } : undefined,
  })
  const setStep = (to: Step) => {
    const i = STEPS.indexOf(to)
    STEPS.forEach((s, j) => {
      if (j < i && m.steps[s] !== 'skipped') m.steps[s] = 'done'
      if (j >= i) m.steps[s] = 'todo'
    })
    m.current = to
    if (i > STEPS.indexOf('find')) m.base_url = BASE
    if (i > STEPS.indexOf('signin')) m.signed_in = true
  }
  // Where the copies are kept, from the selected places, as the engine reports it.
  const backupsOut = () => {
    if (!m.backups.automatic) return { ...m.backups, locations: [] }
    const kind = (id: string) => (id === 'backup.local' ? 'local' : id.startsWith('onedrive') ? 'onedrive' : 'other')
    const locations = m.backups.agents.filter((a) => a.selected).map((a) => ({ id: a.id, name: a.name, kind: kind(a.id) }))
    return { ...m.backups, locations, where: locations.some((l) => l.kind !== 'local') ? 'outside' : 'local_only' }
  }
  const plan = (req: Json): { kind: string; target: string; text: string; params: Record<string, string> }[] => {
    const assistants = (req.assistants as string[]) ?? []
    const expose = ((req.expose as string[]) ?? []).filter((id) => !exposeAll.some((e) => e.entity_id === id && e.exposed))
    const full: { kind: string; target: string; text: string; params: Record<string, string> }[] = req.level === 'full' ? [
      { kind: 'ssh_key', target: '~/.ssh/ha', text: 'engine.change.ssh_key', params: { path: '~/.ssh/ha' } },
      { kind: 'ssh_app', target: 'a0d7b954_ssh', text: 'engine.change.ssh_app', params: {} },
      { kind: 'ssh_login', target: 'ssh', text: 'engine.change.ssh_login', params: {} },
      { kind: 'token', target: 'shell', text: 'engine.change.token_shell', params: { name: 'PlainHome AI Connector: terminal on maja-laptop' } },
      { kind: 'profile', target: '~/.profile', text: 'engine.change.profile', params: { path: '~/.profile' } },
      { kind: 'workdir', target: '~/ha-config', text: 'engine.change.workdir', params: { folder: '/home/maja/ha-config', address: BASE } },
      { kind: 'workdir', target: 'helpers', text: 'engine.change.helpers', params: { folder: '/home/maja/ha-config' } },
      ...assistants.map((a) => ({ kind: 'instructions', target: `/home/maja/.${a}/INSTRUCTIONS.md`, text: 'engine.change.instructions', params: { assistant: assistantNames[a], assistant_id: a, file: `/home/maja/.${a}/INSTRUCTIONS.md` } })),
    ] : []
    return [
      ...assistants.map((a) => ({ kind: 'token', target: `PlainHome AI Connector: ${assistantNames[a]} on maja-laptop`, text: 'engine.change.token', params: { name: `PlainHome AI Connector: ${assistantNames[a]} on maja-laptop`, assistant: assistantNames[a], assistant_id: a } })),
      { kind: 'mcp_entry', target: 'mcp_server', text: 'engine.change.mcp_entry', params: {} },
      { kind: 'mcp_scope', target: 'mcp_server', text: 'engine.change.mcp_scope', params: {} },
      { kind: 'expose', target: `${expose.length} entities`, text: 'engine.change.expose', params: { count: String(expose.length), names: expose.map((id) => exposeAll.find((e) => e.entity_id === id)?.name ?? id).join('\n') } },
      ...assistants.map((a) => ({ kind: 'config_file', target: a === 'codex' ? '~/.codex/config.toml' : '~/.claude.json', text: 'engine.change.config_file', params: { assistant: assistantNames[a], assistant_id: a, file: a === 'codex' ? '/home/maja/.codex/config.toml' : '/home/maja/.claude.json' } })),
      ...full,
    ]
  }
  // The install page walks through the states: Imager missing, then installed (on the second read),
  // opened, then a few polls of preparing, onboarding and ready.
  const inst = { reads: 0, opened: false, polls: 0, way: '', page: 0 }
  const waysData = () => JSON.parse(readFileSync(join(catalogDir, 'installways.json'), 'utf8')) as { ways: unknown[]; links: { installer_download: Record<string, string>; installer_releases: string; secure_boot_guide: Record<string, string>; ha_install_guide: string } }
  const installView = () => ({
    way: inst.way,
    page: inst.page,
    system: process.env.MOCK_SYSTEM === 'darwin' || process.env.MOCK_SYSTEM === 'linux' ? process.env.MOCK_SYSTEM : 'windows',
    links: (() => {
      const l = waysData().links
      const sys = process.env.MOCK_SYSTEM === 'darwin' ? 'darwin' : process.env.MOCK_SYSTEM === 'linux' ? 'other' : 'windows'
      return { installer_download: l.installer_download[sys], installer_releases: l.installer_releases, secure_boot_guide: l.secure_boot_guide.en, ha_install_guide: l.ha_install_guide }
    })(),
    imager: { installed: inst.reads >= 2, running: false, download_url: 'https://downloads.raspberrypi.com/imager/imager_latest.exe', page_url: 'https://www.raspberrypi.com/software/' },
    found:
      inst.polls === 0
        ? []
        : [{ name: 'homeassistant', url: 'http://192.0.2.50', version: inst.polls <= 2 ? '' : '2026.11.2', state: inst.polls <= 2 ? 'preparing' : inst.polls <= 4 ? 'onboarding' : 'ready' }],
  })
  const sleep = (ms: number) => new Promise((r) => setTimeout(r, ms))

  const routes: Record<string, (body: Json, url: URL) => Promise<[number, unknown]> | [number, unknown]> = {
    'GET /api/state': () => [200, state()],
    'GET /api/catalog': (_b, url) => {
      const lang = url.searchParams.get('lang') === 'da' ? 'da' : 'en'
      const all = texts()
      return [200, { lang, languages: [{ code: 'en', name: 'English', reviewed: true }, { code: 'da', name: 'Dansk', reviewed: false }], steps: STEPS.map((id) => ({ id, title: `step.${id}.title` })), texts: lang === 'da' ? { ...all, ...danish } : all, version: '0.3.0-dev+mock', origin: 'https://example.test/project', ideas: ideas(lang), install_ways: waysData().ways, shell: process.env.MOCK_SHELL === 'window' ? 'window' : 'browser' }]
    },
    'POST /api/lang': (b) => { m.lang = String(b.lang); return [200, state()] },
    'POST /api/goto': (b) => { setStep(b.step as Step); return [200, state()] },
    // The real lists (catalog/promise.json) with the templates of one system (MOCK_SYSTEM, default windows).
    'GET /api/promise': (_b, url) => {
      const lang = url.searchParams.get('lang') === 'da' ? 'da' : 'en'
      const sys = process.env.MOCK_SYSTEM === 'darwin' || process.env.MOCK_SYSTEM === 'linux' ? process.env.MOCK_SYSTEM : 'windows'
      const data = JSON.parse(readFileSync(join(catalogDir, 'promise.json'), 'utf8')) as {
        destinations: { id: string; hosts?: string[]; names?: string[] }[]
        links: { id: string; hosts: string[] }[]
        handed_over: { id: string; hosts?: string[] }[]
        files: { id: string; group: string; secret: string; paths: Record<string, string[]> }[]
        asks: { id: string; level: string }[]
        browser_keeps: { id: string; store: string; names: string[] }[]
        outside_control: string[]
        webview: Record<string, { backend: string; maker: string; date: string; status: string; items: { id: string; host?: string; what?: Record<string, string>; result?: Record<string, string> }[] }>
      }
      const w = data.webview[sys]
      return [200, {
        system: sys,
        destinations: data.destinations.map((d) => ({ id: d.id, hosts: [...(d.hosts ?? []), ...(d.names ?? [])] })),
        links: data.links.map((l) => ({ id: l.id, hosts: l.hosts })),
        handed_over: data.handed_over.map((h) => ({ id: h.id, hosts: h.hosts ?? [] })),
        files: data.files.map((f) => ({ id: f.id, group: f.group, secret: f.secret, paths: f.paths[sys] ?? [] })),
        asks: data.asks.map((a) => ({ id: a.id, level: a.level })),
        kept: data.browser_keeps.map((k) => ({ id: k.id, store: k.store, names: k.names })),
        outside: data.outside_control,
        window: { backend: w.backend, maker: w.maker, date: w.date, status: w.status, items: w.items.map((i) => ({ id: i.id, host: i.host, what: i.what?.[lang] ?? i.what?.en ?? '', result: i.result?.[lang] ?? i.result?.en ?? '' })) },
        log_file: sys === 'windows' ? 'C:\\Users\\mock\\AppData\\Local\\plainhome-ai-connector\\plainhome-ai-connector.log' : '/home/mock/.config/plainhome-ai-connector/plainhome-ai-connector.log',
      }]
    },
    'GET /api/install': () => { inst.reads++; return [200, installView()] },
    'POST /api/install/open': () => {
      if (inst.reads < 2) return [409, { error: 'engine.imager_missing' }]
      inst.opened = true
      return [200, installView()]
    },
    'POST /api/install/place': (b) => { inst.way = String(b.way ?? ''); inst.page = Number(b.page ?? 0); return [200, installView()] },
    'POST /api/install/watch': async () => { await sleep(300); if (inst.opened) inst.polls++; return [200, installView()] },
    'POST /api/find/discover': async () => { await sleep(700); return [200, { instances: [{ name: 'Home', base_url: BASE, version: '2026.11.2' }, { name: 'Summer house', base_url: 'http://192.0.2.40:8123', version: '2026.9.1' }] }] },
    'POST /api/find/connect': async (b) => {
      await sleep(500)
      const url = String(b.url)
      if (url.includes('bad')) return [502, { error: 'engine.unreachable', detail: 'GET /api/ -> dial tcp: connection refused' }]
      m.base_url = url.startsWith('http') ? url.replace(/\/$/, '') : `http://${url}`
      const onboarded = !url.includes('fresh')
      if (onboarded) m.steps.find = 'done'
      return [200, { base_url: m.base_url, onboarded }]
    },
    'POST /api/signin/begin': () => [200, { authorize_url: '/__mock/authorize' }],
    'POST /api/check': async () => {
      await sleep(600)
      const facts = state().facts
      if (m.variant === 'fail') return [200, { facts, ok: false, problems: [{ code: 'not_admin', severity: 'block', text: 'problem.not_admin', link: `${BASE}/config/person` }, { code: 'container', severity: 'info', text: 'problem.container_limited' }] }]
      m.steps.check = 'done'
      return [200, { facts, ok: true, problems: [] }]
    },
    'GET /api/backup/status': () => [200, m.backup],
    'POST /api/backup/start': () => {
      m.backup = { state: 'running', stage: 'engine.stage.starting' }
      const stages = ['engine.stage.home_assistant', 'engine.stage.addons', 'engine.stage.folders', 'engine.stage.upload_to_agents']
      stages.forEach((s, i) => setTimeout(() => { m.backup = { state: 'running', stage: s }; emit('backup', m.backup) }, 1500 * (i + 1)))
      setTimeout(() => {
        m.backup = m.variant === 'fail' ? { state: 'failed', error: 'engine.backup_failed' } : { state: 'done', stage: 'engine.stage.done_unencrypted', backup_id: 'a1b2c3', name: 'plainhome-ai-connector safety backup 2026-11-21' }
        if (m.variant !== 'fail') m.steps.backup = 'done'
        emit('backup', m.backup)
      }, 1500 * (stages.length + 1))
      return [200, m.backup]
    },
    'GET /api/assistants': () => [200, { assistants: [
      { id: 'claude_code', installed: true, found: 'app', supported: true, config_path: '~/.claude.json', entry: 'absent', download_url: 'https://claude.com/download',
        app_name: 'Claude', maker: 'Anthropic', description_key: 'ui.assistant.claude_code.desc', sign_up_url: 'https://claude.ai/login', price_url: 'https://claude.com/pricing',
        plan: { need: 'paid', smallest_plan: 'Pro', checked: '2026-11-23', note_key: 'ui.assistant.claude_code.plan_note' } },
      { id: 'antigravity', installed: false, supported: true, entry: 'absent', download_url: 'https://antigravity.google/download',
        app_name: 'Antigravity', maker: 'Google', description_key: 'ui.assistant.antigravity.desc', sign_up_url: 'https://accounts.google.com/signup', price_url: 'https://antigravity.google/pricing',
        plan: { need: 'free', checked: '2026-11-23', note_key: 'ui.assistant.antigravity.plan_note' } },
      { id: 'codex', installed: true, found: 'cli', supported: true, config_path: '~/.codex/config.toml', entry: 'foreign', download_url: 'https://chatgpt.com/download',
        app_name: 'ChatGPT', maker: 'OpenAI', description_key: 'ui.assistant.codex.desc', sign_up_url: 'https://chatgpt.com/', price_url: 'https://chatgpt.com/pricing',
        plan: { need: 'free', checked: '2026-11-23', note_key: 'ui.assistant.codex.plan_note' } },
    ] }],
    'GET /api/expose': () => [200, exposeView],
    'GET /api/mcp': () => [200, { entry: 'absent', scope: 'unknown' }],
    'POST /api/connect/plan': async (b) => { await sleep(400); return [200, { plan_id: `plan-${Date.now().toString(16)}`, changes: plan(b) }] },
    'POST /api/connect/apply': async (b) => {
      const changes = plan(b)
      const applied = []
      let stopped = false
      for (let i = 0; i < changes.length; i++) {
        const c = changes[i]
        if (stopped) {
          const skip = { ...c, ok: false, error: 'engine.not_attempted' }
          applied.push(skip)
          emit('connect', { index: i, change: skip })
          continue
        }
        await sleep(650)
        const last = (b.assistants as string[]).at(-1) ?? ''
        const fails = m.variant === 'fail' && c.kind === 'config_file' && c.params.assistant === assistantNames[last]
        const a = { ...c, ok: !fails, ...(fails ? { error: 'engine.config_write_failed' } : { journal_id: `j${i}`, text: c.text.replace('engine.change.', 'engine.journal.') }) }
        applied.push(a)
        if (fails) stopped = true
        emit('connect', { index: i, change: a })
        if (!fails) m.journal.push({ id: `j${i}`, time: new Date().toISOString(), kind: c.kind, target: c.target, text: c.text.replace('engine.change.', 'engine.journal.'), params: c.params, undone: false })
      }
      const verify = Object.fromEntries(((b.assistants as string[]) ?? []).map((a) => [a, m.variant === 'fail' && a === (b.assistants as string[]).at(-1) ? { ok: false, tools: 0, error: 'engine.verify.unauthorized' } : { ok: true, tools: 23 }]))
      if (!stopped && Object.values(verify).every((v) => v.ok)) m.steps.connect = 'done'
      return [200, { changes: applied, verify }]
    },
    'GET /api/backups': () => {
      m.backupsReads++
      // The second read pretends the user added OneDrive in Home Assistant.
      if (m.backupsReads === 2 && !m.backups.agents.some((a) => a.id.startsWith('onedrive'))) m.backups.agents.push({ id: 'onedrive.01JD4', name: 'OneDrive (maja@example.com)', selected: false })
      return [200, backupsOut()]
    },
    'POST /api/backups/apply': async (b) => {
      await sleep(500)
      if (b.automatic && !m.backups.automatic) {
        m.backups = { ...m.backups, automatic: true, schedule: 'daily at 04:45', emergency_kit_needed: true }
        m.journal.push({ id: 'jb', time: new Date().toISOString(), kind: 'backups', target: 'backup', text: 'engine.journal.backups', params: {}, undone: false })
      }
      if (b.kit_saved) m.backups.emergency_kit_needed = false
      if (!b.automatic) { m.steps.backups = 'skipped'; return [200, backupsOut()] }
      m.backups.agents = m.backups.agents.map((a) => ({ ...a, selected: a.id === 'backup.local' || (b.agents as string[]).includes(a.id) }))
      m.steps.backups = m.backups.emergency_kit_needed ? 'todo' : 'done'
      return [200, backupsOut()]
    },
    'POST /api/assistants/tried': (b) => {
      const id = String(b.id)
      if (!m.journal.some((e) => e.kind === 'tried' && !e.undone && e.target === id)) {
        m.journal.push({ id: `jt-${id}`, time: new Date().toISOString(), kind: 'tried', target: id, text: 'engine.journal.tried', params: { assistant: assistantNames[id] ?? id, assistant_id: id }, undone: false })
      }
      return [200, { entries: m.journal }]
    },
    'POST /api/folder/open': () => [200, { ok: true }],
    'POST /api/folder/delete': () => { for (const e of m.journal) if (e.kind === 'workdir') e.undone = true; return [200, { ok: true }] },
    'GET /api/journal': () => [200, { entries: m.journal }],
    'POST /api/undo': async () => {
      await sleep(800)
      const results = m.journal.filter((e) => !e.undone).map((e, i) => {
        const ok = !(m.variant === 'fail' && i === 0)
        if (ok) e.undone = true
        return ok ? { id: e.id, ok } : { id: e.id, ok, error: 'engine.undo_skipped_changed' }
      })
      return [200, { results }]
    },
    'POST /api/quit': () => [200, {}],
  }

  const demoJournal = () => {
    const t = Date.now() - 4 * 60_000
    m.journal = plan({ assistants: ['claude_code'], expose: exposeView.shared.map((e) => e.entity_id) }).map((c, i) => ({ id: `j${i}`, time: new Date(t + i * 20_000).toISOString(), kind: c.kind, target: c.target, text: c.text.replace('engine.change.', 'engine.journal.'), params: c.params, undone: false }))
    m.journal.push({ id: 'jb', time: new Date(t + 150_000).toISOString(), kind: 'backups', target: 'backup', text: 'engine.journal.backups', params: {}, undone: false })
  }

  return {
    name: 'plainhome-ai-connector-mock-api',
    configureServer(server) {
      server.middlewares.use(async (req: IncomingMessage, res: ServerResponse, next: () => void) => {
        const url = new URL(req.url ?? '/', 'http://127.0.0.1')
        if (url.pathname === '/__mock/set') {
          m = fresh()
          m.variant = url.searchParams.get('variant') === 'fail' ? 'fail' : 'ok'
          m.lang = url.searchParams.get('lang') ?? 'en'
          setStep((url.searchParams.get('step') as Step) ?? 'welcome')
          if (url.searchParams.get('backup') === 'done') m.steps.backup = 'done'
          if (url.searchParams.get('backup') === 'done') m.backup = { state: 'done', stage: 'engine.stage.done_unencrypted', backup_id: 'a1b2c3', name: 'plainhome-ai-connector safety backup 2026-11-21' }
          if (url.searchParams.get('kit') === '1') m.backups = { ...m.backups, automatic: true, schedule: 'daily at 04:45', emergency_kit_needed: true }
          if (m.current === 'done') demoJournal()
          inst.way = url.searchParams.get('way') ?? ''
          inst.page = Number(url.searchParams.get('page') ?? 0)
          res.statusCode = 302
          res.setHeader('Location', `/${url.searchParams.get('signin') === 'failed' ? '?signin=failed' : ''}`)
          return res.end()
        }
        if (url.pathname === '/__mock/authorize') {
          if (m.variant !== 'fail') { m.signed_in = true; m.steps.signin = 'done' }
          res.statusCode = 302
          res.setHeader('Location', m.variant === 'fail' ? '/?signin=failed' : '/')
          return res.end()
        }
        if (url.pathname === '/api/events') {
          res.writeHead(200, { 'Content-Type': 'text/event-stream', 'Cache-Control': 'no-store', Connection: 'keep-alive' })
          res.write(': hello\n\n')
          listeners.add(res)
          req.on('close', () => listeners.delete(res))
          return
        }
        const route = routes[`${req.method} ${url.pathname}`]
        if (!route) return next()
        let raw = ''
        for await (const chunk of req) raw += chunk
        const body = raw ? (JSON.parse(raw) as Json) : {}
        const [status, out] = await route(body, url)
        res.statusCode = status
        res.setHeader('Content-Type', 'application/json')
        res.end(JSON.stringify(out))
      })
    },
  }
}
