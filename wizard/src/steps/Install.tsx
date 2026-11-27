// Install Home Assistant: for a person who has none yet. One page, four parts
// that open in turn: what you need, Raspberry Pi Imager, the card is written,
// and the program looking for the new Home Assistant. The program never writes
// a disk: the Imager does, with a list that offers only Home Assistant OS.
import { useCallback, useEffect, useRef, useState } from 'react'
import type { ApiError } from '../api/client.ts'
import type { InstallInstance, InstallView } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import { Check, Download, Refresh, Spinner } from '../components/Icons.tsx'
import Fold from '../components/Fold.tsx'
import LinkOut from '../components/LinkOut.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { safeUrl } from '../url.ts'
import { toApiError, useCall } from '../useCall.ts'

export const POLL_MS = 10_000
/** After this long a short list of things to check is added; the search goes on. */
export const LONG_WAIT_MS = 30 * 60_000

type Part = 1 | 2 | 3 | 4

// A reload must not send the person back to part 1, so the part and the search time are kept in
// sessionStorage. It may be missing or throw (private windows, some embedded browsers): every
// access is guarded, and the page works as before without it. Nothing else is stored.
const KEY_PART = 'plainhome-ai-connector.install.part'
const KEY_ELAPSED = 'plainhome-ai-connector.install.elapsed'
function store(): Storage | null {
  try {
    return window.sessionStorage ?? null
  } catch {
    return null
  }
}
function saveNum(key: string, n: number) {
  try {
    store()?.setItem(key, String(Math.floor(n)))
  } catch {
    /* no storage: nothing is kept */
  }
}
function loadNum(key: string): number | null {
  try {
    const v = store()?.getItem(key)
    return v != null && /^\d{1,12}$/.test(v) ? Number(v) : null
  } catch {
    return null
  }
}
function clearStored() {
  for (const k of [KEY_PART, KEY_ELAPSED]) {
    try {
      store()?.removeItem(k)
    } catch {
      /* ignore */
    }
  }
}
function loadPart(): Part {
  const n = loadNum(KEY_PART)
  return n === 1 || n === 2 || n === 3 || n === 4 ? n : 1
}

function Heading({ n, id, textKey, done }: { n: number; id: string; textKey: string; done?: boolean }) {
  const { t } = useI18n()
  return (
    <h2 id={id} className="part-head">
      <span className="part-num" aria-hidden="true">
        {done ? <Check /> : n}
      </span>
      {t(textKey)}
    </h2>
  )
}

function Found({ items, onUse, busy }: { items: InstallInstance[]; onUse: (i: InstallInstance) => void; busy: boolean }) {
  const { t } = useI18n()
  return (
    <ul className="choice-list">
      {items.map((i) => (
        <li key={i.url} className="choice">
          <span className="choice-text">
            <span className="choice-title">{i.name}</span>
            <span className="choice-sub">{i.version ? t('ui.find.instance_detail', { address: i.url, version: i.version }) : i.url}</span>
            <span className={`install-state install-state-${i.state}`}>{t(`ui.install.state.${i.state}`)}</span>
            {i.state === 'preparing' && <span className="field-hint">{t('ui.install.state.preparing_note')}</span>}
            {i.state === 'onboarding' && (
              <LinkOut href={i.url} titleKey="ui.install.account_link">
                <span className="field-hint">{t('ui.install.account_soon')}</span>
                <Fold title={t('ui.common.details')}>
                  <p>{t('ui.install.account_desc')}</p>
                </Fold>
              </LinkOut>
            )}
          </span>
          {i.state === 'ready' && (
            <button type="button" className="btn small" onClick={() => onUse(i)} disabled={busy}>
              {busy && <Spinner />}
              {t('ui.install.use_this')}
              <span className="sr-only">{i.url}</span>
            </button>
          )}
        </li>
      ))}
    </ul>
  )
}

export default function Install() {
  const { t, tn } = useI18n()
  const client = useApi()
  const { go, refresh } = useWizard()
  const view = useCall()
  const open = useCall()
  const use = useCall()
  const skip = useCall()
  const [info, setInfo] = useState<InstallView | null>(null)
  const [part, setPart] = useState<Part>(loadPart)
  const [opened, setOpened] = useState(false)
  const [found, setFound] = useState<InstallInstance[]>([])
  const [pollFailed, setPollFailed] = useState(false)
  const [elapsed, setElapsed] = useState(() => (loadPart() === 4 ? (loadNum(KEY_ELAPSED) ?? 0) : 0))
  const [watchError, setWatchError] = useState<ApiError | null>(null)
  const [notReady, setNotReady] = useState(false)

  const read = () =>
    view.run(async () => {
      setInfo(await client.getInstall())
    })

  useEffect(() => {
    saveNum(KEY_PART, part)
  }, [part])
  // Leaving the page, for Find or Welcome, forgets both values.
  useEffect(() => clearStored, [])

  useEffect(() => {
    void read()
    // Read once when the page opens; "Check again" repeats it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  const openImager = () =>
    open.run(async () => {
      const r = await client.installOpen()
      setInfo(r)
      setOpened(true)
    })

  // The poll: only while part 4 shows and the tab is visible, one call at a time.
  // Elapsed time counts only time the search really ran: each finished poll adds the time since the
  // last one, capped, so a laptop that slept does not count the hours it was asleep.
  const last = useRef(0)
  const ran = useRef(loadPart() === 4 ? (loadNum(KEY_ELAPSED) ?? 0) : 0)
  const failKey = useRef('')
  const failCount = useRef(0)
  const alive = useRef(true)
  const polling = useRef(false)
  const poll = useCallback(async () => {
    if (polling.current || document.visibilityState !== 'visible') return
    polling.current = true
    try {
      const r = await client.installWatch()
      if (alive.current) {
        setFound(r.found)
        setPollFailed(false)
        setWatchError(null)
      }
      failKey.current = ''
      failCount.current = 0
    } catch (e) {
      const err = toApiError(e)
      // One failure may be a blip: the calm line. The same error twice in a row is shown in full.
      failCount.current = failKey.current === err.error ? failCount.current + 1 : 1
      failKey.current = err.error
      if (alive.current) {
        setPollFailed(true)
        setWatchError(failCount.current >= 2 ? err : null)
      }
    } finally {
      polling.current = false
      const now = Date.now()
      ran.current += Math.min(Math.max(now - last.current, 0), 2 * POLL_MS)
      last.current = now
      saveNum(KEY_ELAPSED, ran.current)
      if (alive.current) setElapsed(ran.current)
    }
  }, [client])

  useEffect(() => {
    if (part !== 4) return
    alive.current = true
    last.current = Date.now()
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const loop = async () => {
      await poll()
      if (!stopped) timer = setTimeout(() => void loop(), POLL_MS)
    }
    void loop()
    return () => {
      stopped = true
      alive.current = false
      if (timer) clearTimeout(timer)
    }
  }, [part, poll])

  // Fill the chosen address into Find: connect there, then move on. Find opens
  // already connected, with one click (Continue) left.
  // The answer is read as the Find page reads it: only an onboarded instance is a success.
  const choosing = useRef(false)
  const chooseInstance = (i: InstallInstance) => {
    if (choosing.current) return
    choosing.current = true
    setNotReady(false)
    void use
      .run(async () => {
        const r = await client.findConnect(i.url, true)
        if (!r.onboarded) {
          setNotReady(true)
          return
        }
        await refresh()
        await go('find')
      })
      .finally(() => {
        choosing.current = false
      })
  }

  const imager = info?.imager
  const minutes = Math.floor(elapsed / 60_000)
  const download = safeUrl(imager?.download_url)
  const page = safeUrl(imager?.page_url)
  const missing = !!imager && !imager.installed
  const running = !!imager && imager.installed && imager.running && !opened

  return (
    <StepFrame lead={<p>{t('ui.install.lead')}</p>} hideNext>
      <section className="block" aria-labelledby="i-need">
        <Heading n={1} id="i-need" textKey="ui.install.need_heading" done={part > 1} />
        {/* A part that is done shows only its heading; the page stays one short screen. */}
        {part === 1 && (
          <>
            <ul className="marked">
              {[1, 2, 3, 4].map((n) => (
                <li key={n}>
                  <Check className="mark-never" />
                  <span>{t(`ui.install.need.${n}`)}</span>
                </li>
              ))}
            </ul>
            <div className="notice notice-warn">
              <div className="notice-body">
                <p className="notice-title">{t('ui.install.erase_warning')}</p>
              </div>
            </div>
            <div className="actions start">
              <button type="button" className="btn" onClick={() => setPart(2)}>
                {t('ui.install.have_all')}
              </button>
            </div>
          </>
        )}
      </section>

      {part >= 2 && (
        <section className="block" aria-labelledby="i-imager">
          <Heading n={2} id="i-imager" textKey="ui.install.imager_heading" done={part > 2} />
          <div role="status" className="status-line">
            {view.busy && t('ui.install.checking')}
          </div>
          <ErrorNotice error={view.error} onRetry={() => void read()} readOnly />

          {missing && part === 2 && (
            <>
              <p>{t('ui.install.imager_missing')}</p>
              <div className="actions start">
                {download && (
                  <a className="btn" href={download} target="_blank" rel="noopener noreferrer">
                    <Download />
                    {t('ui.install.download')}
                    <span className="sr-only">{t('ui.common.opens_new_tab')}</span>
                  </a>
                )}
                <button type="button" className="btn" onClick={() => void read()} disabled={view.busy}>
                  <Refresh />
                  {t('ui.install.installed_check')}
                </button>
              </div>
              {page && (
                <p className="field-hint">
                  <a href={page} target="_blank" rel="noopener noreferrer">
                    {t('ui.install.other_systems')}
                    <span className="sr-only">{t('ui.common.opens_new_tab')}</span>
                  </a>
                </p>
              )}
            </>
          )}

          {running && part === 2 && (
            <div className="notice notice-warn">
              <div className="notice-body">
                <p className="notice-title">{t('ui.install.imager_running')}</p>
                <button type="button" className="btn small" onClick={() => void read()} disabled={view.busy}>
                  <Refresh />
                  {t('ui.common.check_again')}
                </button>
              </div>
            </div>
          )}

          {imager?.installed && !running && part <= 3 && (
            <>
              {part === 2 && !opened && (
                <p>{t('ui.install.imager_ready')}</p>
              )}
              <div className="actions start">
                <button type="button" className={opened ? 'btn small' : 'btn'} onClick={() => void openImager()} disabled={open.busy}>
                  {open.busy && <Spinner />}
                  {t(opened ? 'ui.install.open_again' : 'ui.install.open')}
                </button>
              </div>
              {part === 2 && (
                <Fold title={t('ui.install.details_imager')}>
                  <p>{t('ui.install.imager_reporting')}</p>
                  <p>{t('ui.install.list_note')}</p>
                  <p>{t('ui.install.permission_note')}</p>
                  <p>{t('ui.install.window_note')}</p>
                </Fold>
              )}
              <ErrorNotice error={open.error} onRetry={open.error?.error === 'engine.imager_missing' ? () => void read() : () => void openImager()} readOnly />
              {open.error?.error === 'engine.imager_missing' && (
                <div className="actions start">
                  {download && (
                    <a className="btn" href={download} target="_blank" rel="noopener noreferrer">
                      <Download />
                      {t('ui.install.download')}
                      <span className="sr-only">{t('ui.common.opens_new_tab')}</span>
                    </a>
                  )}
                </div>
              )}
              {opened && (
                <>
                  <p className="notice-title">{t('ui.install.in_imager')}</p>
                  <ol className="seq">
                    {[1, 2, 3, 4].map((n) => (
                      <li key={n}>{t(`ui.install.step.${n}`)}</li>
                    ))}
                  </ol>
                  {part === 2 && (
                    <div className="actions start">
                      <button type="button" className="btn" onClick={() => setPart(3)}>
                        {t('ui.install.written')}
                      </button>
                    </div>
                  )}
                </>
              )}
            </>
          )}

          {part === 2 && !opened && (
            <div className="actions start">
              <button type="button" className="btn ghost" onClick={() => setPart(3)}>
                {t('ui.install.written_already')}
              </button>
            </div>
          )}
        </section>
      )}

      {part >= 3 && (
        <section className="block" aria-labelledby="i-pi">
          <Heading n={3} id="i-pi" textKey="ui.install.pi_heading" done={part > 3} />
          {part === 3 && (
            <>
              <ol className="seq">
                {[1, 2, 3].map((n) => (
                  <li key={n}>{t(`ui.install.pi.${n}`)}</li>
                ))}
              </ol>
              <div className="actions start">
                <button type="button" className="btn" onClick={() => setPart(4)}>
                  {t('ui.install.pi_on')}
                </button>
              </div>
            </>
          )}
        </section>
      )}

      {part >= 4 && (
        <section className="block" aria-labelledby="i-watch">
          <Heading n={4} id="i-watch" textKey="ui.install.watch_heading" />
          <p>{t('ui.install.slow_short')}</p>
          <Fold title={t('ui.install.details_wait')}>
            <p>{t('ui.install.slow_first_start')}</p>
          </Fold>
          <div role="status" className="status-line">
            {found.length === 0 && <Spinner />}
            {found.length === 0 ? t('ui.install.searching') : t('ui.install.found_heading')}
            {' '}
            {minutes < 1 ? t('ui.install.elapsed_under') : tn('ui.install.elapsed', minutes, { n: minutes })}
          </div>
          {pollFailed && !watchError && <p className="field-hint">{t('ui.install.poll_failed')}</p>}
          <ErrorNotice error={watchError} readOnly />
          {found.length > 0 && <Found items={found} onUse={chooseInstance} busy={use.busy} />}
          {notReady && <p className="field-hint" role="status">{t('ui.install.not_ready')}</p>}
          <ErrorNotice error={use.error} readOnly />
          {elapsed >= LONG_WAIT_MS && (
            <div className="notice notice-info">
              <div className="notice-body">
                <p className="notice-title">{t('ui.install.check_heading')}</p>
                <ul className="marked">
                  {[1, 2, 3, 4].map((n) => (
                    <li key={n}>
                      <Check className="mark-never" />
                      <span>{t(`ui.install.check.${n}`)}</span>
                    </li>
                  ))}
                </ul>
              </div>
            </div>
          )}
        </section>
      )}

      <div className="actions start">
        <button type="button" className="btn ghost" onClick={() => void skip.run(() => go('find'))} disabled={skip.busy}>
          {t('ui.install.have_one')}
        </button>
      </div>
      <ErrorNotice error={skip.error} />
    </StepFrame>
  )
}
