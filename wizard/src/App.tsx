// Loads the state and the catalogue, follows the engine's events, and shows the
// current step. The engine is the source of truth: nothing is stored here.
import { useEffect, useLayoutEffect, useMemo, useState } from 'react'
import fallbackTexts from '../../catalog/locales/en/ui.json'
import { api, type ApiClient, type ApiError } from './api/client.ts'
import { STEP_IDS, type Catalog, type State, type StepId, type Theme } from './api/types.ts'
import ErrorNotice from './components/ErrorNotice.tsx'
import { Shield, Spinner } from './components/Icons.tsx'
import Shell from './components/Shell.tsx'
import { ApiContext, GuideContext, reportPage, useApi, WizardContext, type Choices, type GuideControl, type IdeaView, type Wizard } from './context.ts'
import { I18nContext, makeI18n } from './i18n.ts'
import { browserLang, langChosen, markLangChosen } from './langpick.ts'
import StepView from './steps/StepView.tsx'
import './styles/index.css'
import Stopped from './steps/Stopped.tsx'
import { applyTheme } from './theme.ts'
import { toApiError } from './useCall.ts'

function readSignInFailed(): boolean {
  const params = new URLSearchParams(window.location.search)
  if (params.get('signin') !== 'failed') return false
  params.delete('signin')
  const rest = params.toString()
  window.history.replaceState(null, '', `${window.location.pathname}${rest ? `?${rest}` : ''}${window.location.hash}`)
  return true
}

/** The furthest step the engine reports as active or done, for a way back. */
function lastKnown(s: State): StepId {
  let out: StepId = 'welcome'
  for (const id of STEP_IDS) if (s.steps[id] === 'active' || s.steps[id] === 'done' || s.steps[id] === 'skipped') out = id
  return out
}

async function boot(client: ApiClient): Promise<[State, Catalog]> {
  let s = await client.getState()
  let c = await client.getCatalog(s.lang)
  // First visit in this browser and the engine is still on English: use the
  // browser's language if the catalogue has it.
  if (!langChosen() && s.lang === 'en') {
    // Only at the very start: the engine keeps "English" both for "never chosen" and for "chose
    // English" (maybe in the other window), so a set-up already under way is never switched.
    const pick = s.current === 'welcome' ? browserLang(c.languages) : null
    if (pick && pick !== 'en') {
      // A failed switch is not worth an error screen: keep the English state
      // already loaded. The flag is set either way, so a reload does not retry.
      try {
        const s2 = await client.setLang(pick)
        const c2 = await client.getCatalog(s2.lang)
        s = s2
        c = c2
      } catch {
        // stay in English
      }
    }
    markLangChosen()
  }
  return [s, c]
}

function Root() {
  const client = useApi()
  const [state, setState] = useState<State | null>(null)
  const [catalog, setCatalog] = useState<Catalog | null>(null)
  const [fatal, setFatal] = useState<ApiError | null>(null)
  const [choices, setChoices] = useState<Choices>({ assistants: [], replaceForeign: [], access: null, confirmFull: false })
  const [stopped, setStopped] = useState(false)
  const [ideaView, setIdeaView] = useState<IdeaView | null>(null)
  const [signinFailed] = useState(readSignInFailed)

  const [attempt, setAttempt] = useState(0)

  useEffect(() => {
    let live = true
    boot(client).then(
      ([s, c]) => {
        if (!live) return
        setState(s)
        setCatalog(c)
      },
      (e: unknown) => live && setFatal(toApiError(e)),
    )
    return () => {
      live = false
    }
  }, [client, attempt])

  // After the event stream breaks (it reconnects by itself), re-read the state
  // and let the step re-read its view, so a missed event cannot leave it stale.
  const [resync, setResync] = useState(0)
  useEffect(() => {
    let timer: ReturnType<typeof setTimeout> | undefined
    const close = client.events({
      state: setState,
      error: () => {
        clearTimeout(timer)
        timer = setTimeout(() => {
          client.getState().then(
            (s) => {
              setState(s)
              setResync((n) => n + 1)
            },
            () => undefined,
          )
        }, 1500)
      },
    })
    return () => {
      clearTimeout(timer)
      close()
    }
  }, [client])

  // Another tab (or the engine) changed the language: follow it.
  const stateLang = state?.lang
  useEffect(() => {
    if (!stateLang || !catalog || stateLang === catalog.lang) return
    let live = true
    client.getCatalog(stateLang).then((c) => live && setCatalog(c), () => undefined)
    return () => {
      live = false
    }
  }, [client, stateLang, catalog])

  // Before the page is painted, so the chosen theme never flashes the other one.
  const stateTheme = state?.theme
  useLayoutEffect(() => {
    if (stateTheme) applyTheme(stateTheme)
  }, [stateTheme])

  useEffect(() => {
    if (catalog) document.documentElement.lang = catalog.lang
  }, [catalog])

  const i18n = useMemo(
    () => (catalog ? makeI18n(catalog.texts, catalog.lang, catalog.shell) : makeI18n(fallbackTexts as Record<string, string>, 'en')),
    [catalog],
  )

  const stepTitle = catalog?.steps.find((x) => x.id === state?.current)?.title
  useEffect(() => {
    if (stepTitle) document.title = i18n.t('ui.common.page_title', { step: i18n.t(stepTitle) })
  }, [i18n, stepTitle])

  const guide = useMemo<GuideControl>(() => ({ view: ideaView, open: setIdeaView, close: () => setIdeaView(null) }), [ideaView])
  const current = state?.current
  // When the engine moves to another page by itself (the sign-in ended, say), an idea page does not
  // stay on top of it: the page the person has to deal with shows.
  const [seenCurrent, setSeenCurrent] = useState(current)
  if (current !== seenCurrent) {
    setSeenCurrent(current)
    setIdeaView(null)
  }
  useEffect(() => {
    if (current) reportPage(client, ideaView ? 'guide' : current)
  }, [client, current, ideaView])

  const wizard = useMemo<Wizard | null>(() => {
    if (!state || !catalog) return null
    return {
      state,
      catalog,
      setState,
      go: async (step: StepId) => setState(await client.goto(step)),
      changeLang: async (lang: string) => {
        markLangChosen()
        const s = await client.setLang(lang)
        const c = await client.getCatalog(s.lang)
        setCatalog(c)
        setState(s)
      },
      changeTheme: async (theme: Theme) => setState(await client.setTheme(theme)),
      refresh: async () => setState(await client.getState()),
      resync,
      choices,
      setChoices,
      quit: () => setStopped(true),
    }
  }, [state, catalog, choices, client, resync])

  if (!wizard) {
    return (
      <I18nContext.Provider value={i18n}>
        <main className="boot" aria-busy={!fatal}>
          {fatal && (fatal.status === 401 || fatal.status === 403) ? (
            // The program's session is gone (it was restarted, or this is an old tab).
            <section className="step stopped" aria-labelledby="step-title">
              <Shield className="stopped-icon" />
              <h1 id="step-title">{i18n.t('ui.session.heading')}</h1>
              <p className="lead">{i18n.t('ui.session.body')}</p>
            </section>
          ) : fatal ? (
            <div className="boot-error">
              <ErrorNotice readOnly error={fatal} onRetry={() => {
                setFatal(null)
                setAttempt((n) => n + 1)
              }} />
            </div>
          ) : (
            <Spinner className="boot-spinner" />
          )}
        </main>
      </I18nContext.Provider>
    )
  }

  return (
    <I18nContext.Provider value={i18n}>
      <WizardContext.Provider value={wizard}>
        <GuideContext.Provider value={guide}>
        {stopped ? (
          <Shell quiet>
            <Stopped />
          </Shell>
        ) : (
          <Shell>
            <StepView key={state!.current} step={state!.current} signinFailed={signinFailed} lastKnown={lastKnown(state!)} />
          </Shell>
        )}
        </GuideContext.Provider>
      </WizardContext.Provider>
    </I18nContext.Provider>
  )
}

export default function App({ client = api }: { client?: ApiClient }) {
  return (
    <ApiContext.Provider value={client}>
      <Root />
    </ApiContext.Provider>
  )
}
