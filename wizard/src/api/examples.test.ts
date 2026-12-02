// Runtime half of the drift check: JSON imports widen string unions to `string`,
// so examples.check.ts cannot see a wrong literal. This does.
import { describe, expect, it } from 'vitest'
import examples from './examples.json'
import * as t from './types.ts'
import type { ContractTypes } from './types.ts'

const inList = (list: readonly string[], v: string) => expect(list).toContain(v)

describe('example string unions', () => {
  it.each(Object.entries(examples).filter(([k]) => k !== '_enums').map(([k, v]) => [k, v] as const))('%s uses contract literals', (_k, v) => {
    const walk = (x: unknown): void => {
      if (Array.isArray(x)) return x.forEach(walk)
      if (!x || typeof x !== 'object') return
      const o = x as Record<string, unknown>
      for (const [key, val] of Object.entries(o)) {
        if (key === 'steps' && !Array.isArray(val) && val && typeof val === 'object') {
          Object.entries(val).forEach(([id, status]) => {
            inList(t.STEP_IDS, id)
            inList(t.STEP_STATUSES, status as string)
          })
          continue
        }
        if (key === 'current' || key === 'step') inList(t.STEP_IDS, val as string)
        if (key === 'severity') inList(t.SEVERITIES, val as string)
        if (key === 'kind' && 'target' in o && 'params' in o && 'ok' in o === false && 'undone' in o === false) inList(t.CHANGE_KINDS, val as string)
        if (key === 'entry' && typeof val === 'string') inList('download_url' in o ? t.ENTRY_STATES : t.MCP_ENTRIES, val)
        if (key === 'found' && 'download_url' in o) inList(t.ASSISTANT_FOUND, val as string)
        if (key === 'need' && 'note_key' in o) inList(t.PLAN_NEEDS, val as string)
        if (key === 'scope') inList(t.MCP_SCOPES, val as string)
        if (key === 'state') inList('url' in o ? t.INSTALL_STATES : t.BACKUP_STATES, val as string)
        if (key === 'id' && 'download_url' in o) inList(t.ASSISTANT_IDS, val as string)
        if (key === 'assistants' || key === 'replace_foreign') {
          if (Array.isArray(val) && val.every((e) => typeof e === 'string')) val.forEach((e) => inList(t.ASSISTANT_IDS, e))
        }
        walk(val)
      }
    }
    walk(v)
  })

  it('covers every step id exactly once in State', () => {
    expect(Object.keys(examples.State.steps).sort()).toEqual([...t.STEP_IDS].sort())
  })
})

// Go's enum constants (emitted by the Go test as `_enums`) must equal the TS lists.
describe('enum lists match Go', () => {
  const lists = {
    StepID: t.STEP_IDS,
    StepStatus: t.STEP_STATUSES,
    AssistantID: t.ASSISTANT_IDS,
    AssistantFound: t.ASSISTANT_FOUND,
    PlanNeed: t.PLAN_NEEDS,
    Severity: t.SEVERITIES,
    BackupState: t.BACKUP_STATES,
    EntryState: t.ENTRY_STATES,
    InstallState: t.INSTALL_STATES,
    McpEntry: t.MCP_ENTRIES,
    McpScope: t.MCP_SCOPES,
    ChangeKind: t.CHANGE_KINDS,
    AccessLevel: t.ACCESS_LEVELS,
  } as const satisfies Record<string, readonly string[]>

  it('covers exactly the same enums', () => {
    expect(Object.keys(examples._enums).sort()).toEqual(Object.keys(lists).sort())
  })

  it.each(Object.entries(lists))('%s', (name, list) => {
    const go = (examples._enums as Record<string, string[]>)[name]
    expect([...go].sort()).toEqual([...list].sort())
    expect(new Set(list).size).toBe(list.length)
    if (name === 'StepID') expect(go).toEqual([...list]) // wizard order matters
  })
})

// Runtime half of the coverage check (the compile-time half is examples.check.ts):
// a Go example with no TS type is reported here by name.
describe('coverage', () => {
  // Keys of ContractTypes, kept in sync by the type annotation below.
  const tsTypes: Record<keyof ContractTypes, true> = {
    Catalog: true, Idea: true, InstallWay: true, InstallPage: true, ReportResult: true, TrailRequest: true, Language: true, CatalogStep: true, Facts: true, ImagerInfo: true, InstallInstance: true, InstallView: true, State: true, Instance: true,
    Problem: true, CheckResult: true, BackupStatus: true, BackupCopy: true, KitVerifyRequest: true, KitVerifyResult: true, KitWaiveRequest: true, AssistantPlan: true, Assistant: true, ExposeEntity: true,
    ExposeGroup: true, ExposeDevice: true, ExposeRoom: true, ExposeLocks: true, BackupLocation: true, ExposeView: true, McpView: true, ConnectRequest: true, Change: true,
    AppliedChange: true, VerifyResult: true, ConnectResult: true, BackupAgent: true,
    BackupsView: true, JournalEntry: true, LangRequest: true, ThemeRequest: true, AssistantOpenRequest: true, InstallPlaceRequest: true, InstallLinksView: true, AssistantTriedRequest: true, OKResponse: true, GotoRequest: true,
    ConnectURLRequest: true, BackupsApplyRequest: true, UndoRequest: true, DiscoverResponse: true,
    FindConnectResponse: true, SignInBeginResponse: true, AssistantsResponse: true,
    PlanResponse: true, JournalResponse: true, UndoResult: true, UndoResponse: true,
    ErrorResponse: true, ConnectEvent: true, PromiseView: true, PromiseItem: true, PromiseAsk: true, PromiseKept: true, PromiseFile: true, PromiseWindow: true, PromiseWindowItem: true,
  }
  const jsonTypes = Object.keys(examples).filter((k) => k !== '_enums' && !k.endsWith('_min'))

  it('every JSON example has a TS type', () => {
    expect(jsonTypes.filter((k) => !(k in tsTypes))).toEqual([])
  })
  it('every TS type has a JSON example', () => {
    expect(Object.keys(tsTypes).filter((k) => !jsonTypes.includes(k))).toEqual([])
  })
})
