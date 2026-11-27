// The page around every step: brand, progress, language, and a footer that
// says where the program runs.
import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import type { ApiError } from '../api/client.ts'
import { NavErrorContext, PromiseContext, reportPage, useApi, useGuide, usePromise, useWizard } from '../context.ts'
import Boards from '../steps/Boards.tsx'
import Prompts from '../steps/Prompts.tsx'
import { useI18n } from '../i18n.ts'
import ErrorNotice from './ErrorNotice.tsx'
import LanguageSelect, { LanguageNote } from './LanguageSelect.tsx'
import ThemeSwitch from './ThemeSwitch.tsx'
import PromiseDialog from './PromiseDialog.tsx'
import OriginLink from './OriginLink.tsx'
import ReportButton from './ReportButton.tsx'
import { CompactProgress, ProgressRail } from './ProgressRail.tsx'

export function Mark() {
  return (
    <svg className="mark" viewBox="0 0 32 32" width="28" height="28" aria-hidden="true" focusable="false">
      <path d="M5 14.5L16 5l11 9.5V27H5z" className="mark-house" />
      <circle cx="16" cy="18" r="3.2" className="mark-dot" />
      <path d="M16 21.2V27" className="mark-line" />
    </svg>
  )
}

function Brand() {
  const { t } = useI18n()
  return (
    <p className="brand">
      <Mark />
      <span>{t('ui.common.app_name')}</span>
    </p>
  )
}

function PromiseLink() {
  const { t } = useI18n()
  const { open } = usePromise()
  return (
    <button type="button" className="promise-link" onClick={open}>
      {t('ui.promise.rail_link')}
    </button>
  )
}

export default function Shell({ children, quiet }: { children: ReactNode; quiet?: boolean }) {
  const { t } = useI18n()
  const { state, catalog } = useWizard()
  // A refusal belongs to the page it was shown on: it goes when the page changes.
  const [nav, setNav] = useState<{ error: ApiError; at: string } | null>(null)
  const step = state.current
  const navError = nav && nav.at === step ? nav.error : null
  const current = useRef(step)
  useEffect(() => {
    current.current = step
  }, [step])
  const setNavError = useCallback((e: ApiError | null) => setNav(e ? { error: e, at: current.current } : null), [])
  // The page "what this program sends and stores" opens over whatever step is shown.
  const [promiseOpen, setPromiseOpen] = useState(false)
  const promise = useMemo(() => ({ open: () => setPromiseOpen(true) }), [])
  const client = useApi()
  useEffect(() => {
    if (promiseOpen) reportPage(client, 'promise')
  }, [client, promiseOpen])
  const guide = useGuide()
  return (
    <NavErrorContext.Provider value={setNavError}>
      <PromiseContext.Provider value={promise}>
      <div className={`app${quiet ? ' is-quiet' : ''}`} inert={promiseOpen}>
        <a className="skip" href="#main">
          {t('ui.common.skip')}
        </a>
        {!quiet && (
          <aside className="side">
            <div className="side-inner">
              <div className="side-scroll">
              <Brand />
              <ProgressRail />
              <LanguageNote />
              {/* The privacy line, the links and the version: at the foot of the scrolling part, so that at a low
                  window the steps, the idea pages and these all stay reachable by scrolling. */}
              <div className="side-note">
                <p>{t('ui.common.local_note')}</p>
                <p>
                  <PromiseLink />
                </p>
                <div>
                  <ReportButton />
                </div>
                <div className="side-origin">
                  <OriginLink />
                  {catalog.version && <p className="side-version">{t('ui.rail.version', { version: catalog.version })}</p>}
                </div>
              </div>
              </div>
              {/* Pinned to the lower left: never pushed out of view by the steps above. */}
              <div className="side-pickers">
                <LanguageSelect />
                <ThemeSwitch />
              </div>
            </div>
          </aside>
        )}
        <div className="main-col">
          <header className="topbar">
            <span className="topbar-brand">
              <Brand />
            </span>
            {/* Where the rail is folded away the same two choices sit here. */}
            {!quiet && (
              <div className="topbar-pickers">
                <LanguageSelect />
                <ThemeSwitch />
              </div>
            )}
          </header>
          {!quiet && <CompactProgress />}
          <main id="main" className={guide.view === 'boards' && !quiet ? 'main main-wide' : 'main'}>
            <ErrorNotice error={navError} readOnly />
            {guide.view && !quiet ? guide.view === 'boards' ? <Boards /> : <Prompts /> : children}
          </main>
          {/* On narrow screens the rail is folded away; the same two lines close the page. */}
          {!quiet && (
            <footer className="narrow-foot">
              <LanguageNote />
              <p>{t('ui.common.local_note')}</p>
              <p>
                <PromiseLink />
              </p>
              <div>
                <ReportButton />
              </div>
              <div className="side-origin">
                  <OriginLink />
                  {catalog.version && <p className="side-version">{t('ui.rail.version', { version: catalog.version })}</p>}
                </div>
            </footer>
          )}
        </div>
      </div>
      {promiseOpen && <PromiseDialog onClose={() => setPromiseOpen(false)} />}
      </PromiseContext.Provider>
    </NavErrorContext.Provider>
  )
}
