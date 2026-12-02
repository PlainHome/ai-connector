// A guided way (mini PC, virtual machine): one page per step, from the data in catalog/installways.json.
// Every page has one primary button that says what was done, Back (on the first page: "Choose another
// way"), "Looks different?", and "I already have Home Assistant". A page limited to other systems is
// skipped both ways. The last page is the shared search for the new Home Assistant.
import type { ReactNode } from 'react'
import type { InstallLinksView, InstallWay, InstallWayId } from '../../api/types.ts'
import { Back } from '../../components/Icons.tsx'
import StepFrame from '../../components/StepFrame.tsx'
import { useI18n } from '../../i18n.ts'
import { useFocusOnMove } from './focus.ts'
import { PAGE_TEXTS } from './texts.ts'
import Watch from './Watch.tsx'
import { shownOn, stepFrom } from './ways.ts'
import WayPage, { Different, PageHeading } from './WayPage.tsx'

interface Props {
  way: InstallWay
  page: number
  links: InstallLinksView
  system: string
  onMove: (page: number) => void
  onChangeWay: () => void
  /** "Choose another way" (when asked for) and "I already have Home Assistant". */
  footer: (withChange: boolean) => ReactNode
  notice: ReactNode
  moved: { current: boolean }
}

export default function GuidedWay({ way, page, links, system, onMove, onChangeWay, footer, notice, moved }: Props) {
  const { t } = useI18n()
  useFocusOnMove(`${way.id}.${page}`, moved)
  const pages = way.pages
  const current = pages[page]
  if (!current) return null
  const shown = pages.filter((p) => shownOn(p, system))
  const n = shown.indexOf(current) + 1
  const prev = stepFrom(pages, page, -1, system)
  const next = stepFrom(pages, page, 1, system)
  const first = prev < 0
  const isWatch = current.id === 'watch'
  const texts = PAGE_TEXTS[`${way.id}.${current.id}`]

  const back = first ? (
    <button type="button" className="btn ghost" onClick={onChangeWay}>
      <Back />
      {t('ui.install.way.change')}
    </button>
  ) : (
    <button type="button" className="btn ghost" onClick={() => onMove(prev)}>
      <Back />
      {t('ui.common.back')}
    </button>
  )
  const primary =
    !isWatch && texts && next >= 0 ? (
      <button type="button" className="btn primary next" onClick={() => onMove(next)}>
        {t(texts.next)}
      </button>
    ) : undefined

  return (
    <StepFrame hideNext hideBack navStart={back} navEnd={primary}>
      {notice}
      {isWatch ? (
        <section className="block way-page" aria-labelledby="i-watch">
          <PageHeading n={n} id="i-watch" text={t('ui.install.watch_heading')} />
          <Watch way={way.id as InstallWayId} />
          <Different textKey="ui.install.watch.different" />
        </section>
      ) : (
        <WayPage way={way.id} page={current} n={n} system={system} links={links} />
      )}
      {footer(!first)}
    </StepFrame>
  )
}
