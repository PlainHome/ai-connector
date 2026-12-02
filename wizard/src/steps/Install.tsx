// Install Home Assistant: for a person who has none yet. The step first offers the ways (Raspberry Pi,
// mini PC, virtual machine), then shows the chosen way's pages. The engine keeps the way and the page
// (state.json), so a reload or a restart of the program opens where the person was. The program never
// writes a disk and starts no program on the mini PC and virtual machine ways: it opens links.
import { useEffect, useRef, useState } from 'react'
import type { InstallView, InstallWay, InstallWayId } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { toApiError, useCall } from '../useCall.ts'
import type { ApiError } from '../api/client.ts'
import Chooser from './install/Chooser.tsx'
import GuidedWay from './install/GuidedWay.tsx'
import PiWay from './install/PiWay.tsx'
import { clearStored } from './install/storage.ts'
import { isWayId } from './install/texts.ts'
import { shownOn, stepFrom } from './install/ways.ts'

export { LONG_WAIT_MS, POLL_MS } from './install/Watch.tsx'

interface Place {
  way: InstallWayId | ''
  page: number
}
const NOWHERE: Place = { way: '', page: 0 }

const offeredOn = (w: InstallWay, system: string | null) => !w.systems || system === null || w.systems.includes(system)

/**
 * The place as the engine keeps it, checked against the data: an unknown way is the chooser (null), a
 * page out of range is the nearest one, and a page this system does not show is the next one it does.
 */
function resolve(ways: InstallWay[], place: Place, system: string | null): { way: InstallWay; id: InstallWayId; page: number } | null {
  const way = place.way === '' ? undefined : ways.find((w) => w.id === place.way && offeredOn(w, system))
  if (!way || !isWayId(way.id) || way.pages.length === 0) return null
  let page = Math.min(Math.max(Math.trunc(place.page) || 0, 0), way.pages.length - 1)
  if (system !== null && !shownOn(way.pages[page], system)) {
    const nearest = stepFrom(way.pages, page, 1, system)
    page = nearest >= 0 ? nearest : Math.max(stepFrom(way.pages, page, -1, system), 0)
  }
  return { way, id: way.id, page }
}

export default function Install() {
  const { t } = useI18n()
  const client = useApi()
  const { go, catalog } = useWizard()
  const view = useCall()
  const skip = useCall()
  const [info, setInfo] = useState<InstallView | null>(null)
  const [place, setPlace] = useState<Place | null>(null)
  // The error of the latest place save only (an older save's outcome says nothing about the page on screen).
  const [saveError, setSaveError] = useState<ApiError | null>(null)
  // The system the program runs on (windows, darwin, linux) comes with the install view: a page made for
  // another system is skipped, and a page not yet tried on this one says so and shows no picture.
  const system = info === null ? null : (info.system ?? '')
  const ways = catalog.install_ways ?? []

  const read = () =>
    void view.run(async () => {
      const r = await client.getInstall()
      setInfo(r)
      // Only the first answer sets the place; later reads (check again) leave it alone.
      setPlace((p) => p ?? { way: r.way ?? '', page: r.page ?? 0 })
    })

  useEffect(() => {
    read()
    // Read once when the page opens; "Check again" repeats it.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // Leaving the page, for Find or Welcome, forgets the search time.
  useEffect(() => clearStored, [])

  // Every move is saved through the engine, in order. The page moves at once and does not wait for the
  // answer: when saving fails, the saved place stays behind the page on screen, and the error box offers to
  // save the place on screen again. Only the latest save sets or clears the box.
  const current = useRef<Place>(NOWHERE)
  const queue = useRef<Promise<unknown> | null>(null)
  const latest = useRef(0)
  const moved = useRef(false)
  const sameTask = useRef(false)
  // The click count of the click being handled: the second click of a double click says 2.
  const clickCount = useRef(1)
  useEffect(() => {
    const note = (e: MouseEvent) => {
      clickCount.current = e.detail
    }
    document.addEventListener('click', note, true)
    return () => document.removeEventListener('click', note, true)
  }, [])
  const enqueue = (p: Place) => {
    const prev = queue.current
    const job: Promise<unknown> = prev ? prev.catch(() => undefined).then(() => client.installPlace(p.way, p.page)) : client.installPlace(p.way, p.page)
    queue.current = job
    void job.finally(() => {
      if (queue.current === job) queue.current = null
    }).catch(() => undefined)
    return job
  }
  const persist = (p: Place) => {
    const mine = ++latest.current
    setSaveError(null)
    enqueue(p).then(
      () => {
        if (latest.current === mine) setSaveError(null)
      },
      (e: unknown) => {
        if (latest.current === mine) setSaveError(toApiError(e))
      },
    )
  }
  // guarded: a guided page (the button stays in the same place on the next page, so the second click of a
  // double click would press the next page's button). The Raspberry Pi parts have different buttons.
  const move = (p: Place, guarded = true) => {
    if (guarded && (clickCount.current > 1 || sameTask.current)) return
    // A second move in the same task is the same click twice (nothing a person can do).
    sameTask.current = true
    setTimeout(() => (sameTask.current = false), 0)
    moved.current = true
    if (p.way === '' || p.way !== current.current.way) clearStored()
    current.current = p
    setPlace(p)
    persist(p)
  }
  // "I already have Home Assistant": the place is reset (so the step opens at the ways when the person
  // comes back), then Find opens. A reset that fails does not keep the person here.
  const haveOne = () =>
    void skip.run(async () => {
      current.current = NOWHERE
      latest.current++
      await enqueue(NOWHERE).catch(() => undefined)
      await go('find')
    })

  const footer = (withChange: boolean) => (
    <>
      <div className="actions start way-foot">
        {withChange && (
          <button type="button" className="btn ghost" onClick={() => move(NOWHERE)}>
            {t('ui.install.way.change')}
          </button>
        )}
        <button type="button" className="btn ghost" onClick={haveOne} disabled={skip.busy}>
          {t('ui.install.have_one')}
        </button>
      </div>
      <ErrorNotice error={skip.error} />
    </>
  )
  const notice = <ErrorNotice error={saveError} onRetry={() => persist(current.current)} />

  // What "try again" saves: the place on screen.
  const shownAt = place === null ? null : resolve(ways, place, system)
  const shownWay = shownAt?.id ?? ''
  const shownPage = shownAt?.page ?? 0
  useEffect(() => {
    current.current = { way: shownWay, page: shownPage }
  }, [shownWay, shownPage])

  if (place === null) {
    // The first read of the place failed: say so, with a way to try again. While it is on its way nothing
    // shows (a frame with a heading before the page is there would let a reader meet an empty step).
    if (!view.error) return null
    return (
      <StepFrame lead={<p>{t('ui.install.lead')}</p>} hideNext>
        <ErrorNotice error={view.error} onRetry={read} readOnly />
        {footer(false)}
      </StepFrame>
    )
  }

  const at = resolve(ways, place, system)
  if (at === null) {
    const offered = ways.filter((w) => offeredOn(w, system))
    return <Chooser ways={offered} onChoose={(id) => move({ way: id, page: 0 })} footer={footer(false)} notice={notice} moved={moved} />
  }
  const { way, page } = at
  if (way.id === 'pi') {
    return (
      <PiWay
        page={page}
        info={info}
        setInfo={setInfo}
        read={read}
        view={view}
        onMove={(n) => move({ way: 'pi', page: n }, false)}
        footer={footer(true)}
        notice={notice}
      />
    )
  }
  return (
    <GuidedWay
      way={way}
      page={page}
      links={info?.links ?? { installer_download: '', installer_releases: '', secure_boot_guide: '', ha_install_guide: '' }}
      system={system ?? ''}
      onMove={(n) => move({ way: at.id, page: n })}
      onChangeWay={() => move(NOWHERE)}
      footer={footer}
      notice={notice}
      moved={moved}
    />
  )
}
