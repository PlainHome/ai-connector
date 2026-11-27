// Shared contexts: the API client (tests pass a fake) and the wizard state.
import { createContext, useContext } from 'react'
import { api, type ApiClient, type ApiError } from './api/client.ts'
import type { AccessLevel, AssistantId, Catalog, State, StepId, Theme } from './api/types.ts'

export const ApiContext = createContext<ApiClient>(api)
export const useApi = (): ApiClient => useContext(ApiContext)

/** Choices made in the browser that the engine only sees in ConnectRequest. */
export interface Choices {
  assistants: AssistantId[]
  replaceForeign: AssistantId[]
  access: AccessLevel | null
  /** The tick that Full helper needs before Continue. */
  confirmFull: boolean
}

export interface Wizard {
  state: State
  catalog: Catalog
  setState: (s: State) => void
  /** Moves to a step through the engine; throws ApiError when it refuses. */
  go: (step: StepId) => Promise<void>
  changeLang: (lang: string) => Promise<void>
  changeTheme: (theme: Theme) => Promise<void>
  /** Re-reads the state from the engine (after an action that may change step statuses). */
  refresh: () => Promise<void>
  /** Bumped after the event stream reconnected: steps re-read their views. */
  resync: number
  choices: Choices
  setChoices: (c: Choices) => void
  /** The program was stopped from the Done page. */
  quit: () => void
}

export const WizardContext = createContext<Wizard | null>(null)

/** Where the progress rail reports a refused click: the main column shows it, not the narrow rail. */
export const NavErrorContext = createContext<(e: ApiError | null) => void>(() => undefined)

/** Opens the page "What this program sends and stores" over the wizard. */
export const PromiseContext = createContext<{ open: () => void }>({ open: () => undefined })
export const usePromise = () => useContext(PromiseContext)

export function useWizard(): Wizard {
  const w = useContext(WizardContext)
  if (!w) throw new Error('useWizard outside WizardContext')
  return w
}

/** Steps the engine marks done when the user moves forward from them. */
export const UI_STEPS: StepId[] = ['welcome', 'install', 'assistants', 'access']

/** True when the engine counts the step as finished (done or skipped). */
export function engineFinished(state: State, step: StepId): boolean {
  if (UI_STEPS.includes(step)) return true
  const s = state.steps[step]
  return s === 'done' || s === 'skipped'
}

export function stepOrder(catalog: Catalog): StepId[] {
  return catalog.steps.map((s) => s.id)
}

export function neighbour(catalog: Catalog, step: StepId, delta: 1 | -1): StepId | null {
  // The install step is optional and reached by its own button: Welcome and
  // Find skip it, so the default path stays Welcome, Find.
  const order = stepOrder(catalog).filter((id) => id !== 'install' || step === 'install')
  const i = order.indexOf(step)
  return order[i + delta] ?? null
}

/** Steps shown in the progress rail: all of them. The optional install step is always the first row. */
export function visibleSteps(catalog: Catalog): Catalog['steps'] {
  return catalog.steps
}

/** True when the install row is shown as an optional extra: not current and not done. */
export function installIsExtra(state: State): boolean {
  return state.current !== 'install' && state.steps.install !== 'done'
}

/**
 * Steps counted in "step n of total": the optional install step only while it
 * is the current one or done.
 */
export function countedSteps(catalog: Catalog, state: State): Catalog['steps'] {
  return catalog.steps.filter((s) => s.id !== 'install' || !installIsExtra(state))
}

/** Full helper needs a Supervisor; no facts count as none. */
export const fullAvailable = (state: State): boolean => state.facts?.has_supervisor === true

/** What is really chosen: Full that is not available any more counts as nothing chosen. */
export function effectiveAccess(choices: Choices, state: State): { access: AccessLevel | null; confirmFull: boolean } {
  if (choices.access === 'full' && !fullAvailable(state)) return { access: null, confirmFull: false }
  return { access: choices.access, confirmFull: choices.access === 'full' && choices.confirmFull }
}

/** The two pages of ideas, shown in place of the current step. */
export type IdeaView = 'prompts' | 'boards'
export interface GuideControl {
  /** Which idea page shows, or null when the current step does. */
  view: IdeaView | null
  open: (view: IdeaView) => void
  close: () => void
}
export const GuideContext = createContext<GuideControl>({ view: null, open: () => undefined, close: () => undefined })
export const useGuide = () => useContext(GuideContext)

/** Everything the wizard needs is done: the connection and the backups are finished. */
export function setupFinished(state: State): boolean {
  const done = (s?: string) => s === 'done' || s === 'skipped'
  return state.steps.connect === 'done' && done(state.steps.backups)
}

/** Tells the program which page is shown, for its log. Nothing else travels and a failure is of no interest. */
export function reportPage(client: ApiClient, page: string): void {
  try {
    void Promise.resolve()
      .then(() => client.trail(page))
      .catch(() => undefined)
  } catch {
    // nothing to do
  }
}
