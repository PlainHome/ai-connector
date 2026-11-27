// Every ui.* key the code uses exists in catalog/locales/en/ui.json, including
// the ones built from known value lists.
import { describe, expect, it } from 'vitest'
import promise from '../../catalog/locales/en/promise.json'
import ui from '../../catalog/locales/en/ui.json'
import { ASSISTANT_IDS, STEP_STATUSES } from './api/types.ts'
import { PROVIDERS } from './backups.ts'
import { KEPT_PARTS, SECRET_KINDS } from './promise.ts'

const texts = { ...ui, ...promise } as Record<string, string>
const RISKY = ['lock', 'alarm_control_panel', 'cover', 'valve', 'switch', 'siren', 'camera', 'climate', 'water_heater', 'script', 'automation', 'scene', 'button', 'input_button', 'vacuum', 'lawn_mower', 'remote']

// Source files as text, through Vite (the app's tsconfig has no Node types).
const files = import.meta.glob(['./**/*.{ts,tsx}', '!./**/*.test.{ts,tsx}', '!./test/**', '!./api/**'], {
  query: '?raw',
  import: 'default',
  eager: true,
}) as Record<string, string>

describe('ui text keys', () => {
  it('every literal ui.* / error.* key in the code exists', () => {
    const used = new Set<string>()
    for (const src of Object.values(files)) {
      for (const m of src.matchAll(/['"]((?:ui|error)\.[a-z0-9_.]+[a-z0-9_])['"]/g)) used.add(m[1])
    }
    expect(used.size).toBeGreaterThan(100)
    // A plural base (used through tn) exists as base.one and base.other.
    const known = (k: string) => k in texts || (`${k}.one` in texts && `${k}.other` in texts)
    expect([...used].filter((k) => !known(k))).toEqual([])
  })

  it('built keys exist for every value they can take', () => {
    const want = [
      ...STEP_STATUSES.map((s) => `ui.status.${s}`),
      ...['planned', 'running', 'ok', 'failed', 'skipped'].map((s) => `ui.plan.state.${s}`),
      ...ASSISTANT_IDS.map((a) => `ui.assistant.${a}.name`),
      ...ASSISTANT_IDS.flatMap((a) => ['restart', 'desc', 'plan_note'].map((s) => `ui.assistant.${a}.${s}`)),
      ...['free', 'paid', 'unknown'].map((n) => `ui.assistants.cost.${n}`),
      ...['cli', 'settings'].map((n) => `ui.assistants.found.${n}`),
      ...['1', '2', '3'].map((n) => `ui.promise.top.${n}`),
      ...['read', 'sign_in', 'safety_backup', 'access_keys', 'assistant_connection', 'share_devices', 'auto_backups', 'ssh_app'].flatMap((a) => [`ui.promise.asks.${a}.name`, `ui.promise.asks.${a}.what`]),
      ...['session_cookie', 'language_flag', 'install_progress', 'assistants_picked', 'clipboard', 'browser_own'].flatMap((k) => KEPT_PARTS.map((p) => `ui.promise.kept.${k}.${p}`)),
      ...SECRET_KINDS.map((k) => `ui.promise.secret.${k}`),
      ...['windows', 'darwin', 'linux'].map((k) => `ui.promise.window.${k}`),
      ...RISKY.flatMap((d) => [`ui.risk.${d}`, `ui.domain.${d}`]),
      ...PROVIDERS.flatMap((p) => ['', '.about', '.link', '.link_desc'].map((s) => `ui.backups.provider.${p.id}${s}`)),
    ]
    expect(want.filter((k) => !(k in texts))).toEqual([])
  })

  it('every kind the engine lists has a plain name', () => {
    const kinds = 'light switch sensor binary_sensor climate cover fan humidifier media_player scene script automation vacuum water_heater lock alarm_control_panel button input_button input_boolean camera valve siren remote lawn_mower weather calendar todo'.split(' ')
    expect(kinds.filter((k) => !(`ui.domain.${k}` in texts))).toEqual([])
  })

  it('only ui.* and error.* keys, and no exclamation marks', () => {
    for (const [k, v] of Object.entries(texts)) {
      expect(k).toMatch(/^(ui|error)\./)
      expect(v).not.toContain('!')
    }
  })
})
