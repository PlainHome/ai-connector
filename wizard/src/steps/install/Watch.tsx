// The last page of every install way: the program looks for the new Home Assistant on the network, shows
// what it found, and leads on to Find with the chosen address. Shared by the Raspberry Pi, mini PC and
// virtual machine ways; only the list of things to check after a long wait differs per way.
import { useCallback, useEffect, useId, useRef, useState } from 'react'
import type { ApiError } from '../../api/client.ts'
import type { InstallInstance, InstallWayId } from '../../api/types.ts'
import ErrorNotice from '../../components/ErrorNotice.tsx'
import Fold from '../../components/Fold.tsx'
import { Check, Spinner } from '../../components/Icons.tsx'
import LinkOut from '../../components/LinkOut.tsx'
import { useApi, useWizard } from '../../context.ts'
import { useI18n } from '../../i18n.ts'
import { toApiError, useCall } from '../../useCall.ts'
import { CHECKS } from './texts.ts'
import { KEY_ELAPSED, loadNum, saveNum } from './storage.ts'

export const POLL_MS = 10_000
/** After this long a short list of things to check is added; the search goes on. */
export const LONG_WAIT_MS = 30 * 60_000

const RANK: Record<string, number> = { new: 0, old: 2 }
const rankOf = (i: InstallInstance) => RANK[i.mark ?? ''] ?? 1

function Found({ items, onUse, busy }: { items: InstallInstance[]; onUse: (i: InstallInstance) => void; busy: boolean }) {
  const { t } = useI18n()
  // The old one asks before it is used: this is the address being asked about.
  const [asking, setAsking] = useState<string | null>(null)
  const noRef = useRef<HTMLButtonElement>(null)
  const useBtns = useRef(new Map<string, HTMLButtonElement | null>())
  const refocus = useRef<string | null>(null)
  const uid = useId()
  useEffect(() => {
    if (asking) noRef.current?.focus() // the question is announced and "No" is the safe default
    else if (refocus.current) {
      // After "No" the row's own button is back: keyboard focus goes to it, not to the top of the page.
      useBtns.current.get(refocus.current)?.focus()
      refocus.current = null
    }
  }, [asking])
  // New first, then unmarked, then old (the engine sorts too; this keeps the page right on its own).
  const sorted = items.map((i, n) => ({ i, n })).sort((a, b) => rankOf(a.i) - rankOf(b.i) || a.n - b.n).map((x) => x.i)
  // One main button per page: the first new Home Assistant that is ready.
  const mainUrl = sorted.find((i) => i.mark === 'new' && i.state === 'ready')?.url
  return (
    <ul className="choice-list">
      {sorted.map((i) => (
        <li key={i.url} className={i.mark === 'old' && asking === i.url ? 'choice choice-asking' : 'choice'}>
          <span className="choice-text">
            <span className="choice-title" id={`${uid}-${i.url}`}>{i.name}</span>
            {i.mark === 'new' && <span className="install-state install-state-new">{t('ui.install.watch.mark_new')}</span>}
            {i.mark === 'old' && <span className="install-state install-state-old">{t('ui.install.watch.mark_old')}</span>}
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
          {i.state === 'ready' && !(i.mark === 'old' && asking === i.url) && (
            <button
              ref={(el) => { useBtns.current.set(i.url, el) }}
              type="button"
              className={i.url === mainUrl ? 'btn primary' : 'btn small'}
              onClick={() => (i.mark === 'old' ? setAsking(i.url) : onUse(i))}
              disabled={busy}
            >
              {busy && <Spinner />}
              {t('ui.install.use_this')}
              <span className="sr-only">{i.url}</span>
            </button>
          )}
          {i.mark === 'old' && asking === i.url && (
            <div className="notice notice-info" role="group" aria-labelledby={`${uid}-${i.url}`}>
              <div className="notice-body">
                <p className="notice-title">{t('ui.install.watch.ask_old')}</p>
                <div className="actions start">
                  <button type="button" className="btn small" onClick={() => { setAsking(null); onUse(i) }} disabled={busy}>
                    {t('ui.install.watch.ask_yes')}
                  </button>
                  <button ref={noRef} type="button" className="btn ghost" onClick={() => { refocus.current = i.url; setAsking(null) }}>
                    {t('ui.install.watch.ask_no')}
                  </button>
                </div>
              </div>
            </div>
          )}
        </li>
      ))}
    </ul>
  )
}

export default function Watch({ way }: { way: InstallWayId }) {
  const { t, tn } = useI18n()
  const client = useApi()
  const { go, refresh } = useWizard()
  const use = useCall()
  const typed = useCall()
  const [found, setFound] = useState<InstallInstance[]>([])
  const [pollFailed, setPollFailed] = useState(false)
  const [elapsed, setElapsed] = useState(() => loadNum(KEY_ELAPSED) ?? 0)
  const [watchError, setWatchError] = useState<ApiError | null>(null)
  const [notReady, setNotReady] = useState(false)

  // The poll: only while this part shows and the tab is visible, one call at a time.
  // Elapsed time counts only time the search really ran: each finished poll adds the time since the
  // last one, capped, so a laptop that slept does not count the hours it was asleep.
  const last = useRef(0)
  const ran = useRef(elapsed)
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
      // After a change of way the stored time was cleared: a late answer must not write it back.
      if (alive.current) {
        saveNum(KEY_ELAPSED, ran.current)
        setElapsed(ran.current)
      }
    }
  }, [client])

  useEffect(() => {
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
  }, [poll])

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

  const minutes = Math.floor(elapsed / 60_000)
  return (
    <>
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
              {CHECKS[way].map((key) => (
                <li key={key}>
                  <Check className="mark-never" />
                  <span>{t(key)}</span>
                </li>
              ))}
            </ul>
          </div>
        </div>
      )}
      {/* The search can miss a Home Assistant (a network that blocks the announcement, a virtual machine
          without a bridged network): the address shown on its screen can always be typed instead. */}
      <div className="actions start">
        <button type="button" className="btn ghost" onClick={() => void typed.run(() => go('find'))} disabled={typed.busy}>
          {t('ui.install.type_address')}
        </button>
      </div>
      <ErrorNotice error={typed.error} />
    </>
  )
}
