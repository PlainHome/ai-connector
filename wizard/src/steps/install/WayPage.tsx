// One page of a guided way (mini PC, virtual machine): one step, with its title, the sentences a person must
// meet before the thing they warn about, the step itself, the link it needs, a picture of the other
// program's screen where we have one, and "Looks different?" for a newer version than the picture.
import type { InstallLinksView, InstallPage } from '../../api/types.ts'
import Fold from '../../components/Fold.tsx'
import { Download, External } from '../../components/Icons.tsx'
import { Shot, type ShotId } from '../../components/shots/index.ts'
import { useI18n } from '../../i18n.ts'
import { safeUrl } from '../../url.ts'
import { PAGE_HEADING_ATTR } from './focus.ts'
import { LINK_LABELS, BODY_NOT_ON, PAGE_EXTRA, PAGE_TEXTS, UNTRIED, UNTRIED_UNKNOWN, WARN_AFTER_BODY, WARN_BEFORE_BODY, WARN_NOT_ON } from './texts.ts'
import { isKnownSystem } from './ways.ts'

const SHOT_IDS: readonly string[] = ['win_smartscreen', 'win_setup', 'hai_choose', 'hai_admin', 'hai_stick', 'hai_done', 'live_disks', 'live_done'] satisfies readonly ShotId[]
const isShotId = (s: string | undefined): s is ShotId => !!s && SHOT_IDS.includes(s)

/** The heading of a part of the install step, with its number in a circle. */
export function PageHeading({ n, id, text }: { n: number; id: string; text: string }) {
  return (
    <h2 id={id} className="part-head" tabIndex={-1} {...{ [PAGE_HEADING_ATTR]: '' }}>
      <span className="part-num" aria-hidden="true">
        {n}
      </span>
      {text}
    </h2>
  )
}

/** A fold "Looks different?" with what to do when the screen does not match, and how to go back. */
export function Different({ textKey }: { textKey: string }) {
  const { t } = useI18n()
  return (
    <Fold title={t('ui.install.different')}>
      <p>{t(textKey)}</p>
    </Fold>
  )
}

/** A sentence with one address in it, the address as a link that opens in a new tab. */
function SentenceWithLink({ textKey, param, url }: { textKey: string; param: string; url: string }) {
  const { t } = useI18n()
  const mark = '\u0000'
  const [before, after = ''] = t(textKey, { [param]: mark }).split(mark)
  return (
    <p className="field-hint">
      {before}
      <a href={url} target="_blank" rel="noopener noreferrer">
        {url}
        <span className="sr-only">{t('ui.common.opens_new_tab')}</span>
      </a>
      {after}
    </p>
  )
}

interface Props {
  way: string
  page: InstallPage
  /** Its number among the pages this system shows. */
  n: number
  system: string
  links: InstallLinksView
}

export default function WayPage({ way, page, n, system, links }: Props) {
  const { t } = useI18n()
  const at = `${way}.${page.id}`
  const texts = PAGE_TEXTS[at]
  if (!texts) return null
  // An unknown system counts as untried everywhere: no picture of a screen we have not seen there.
  const triedOn = !page.untried || page.untried.length === 0 ? true : isKnownSystem(system) ? !page.untried.includes(system) : false
  const untried = triedOn ? undefined : (UNTRIED[system] ?? UNTRIED_UNKNOWN)
  const extras = (PAGE_EXTRA[at] ?? []).filter((x) => !x.systems || x.systems.includes(system))
  const before = WARN_BEFORE_BODY[at]
  const after = WARN_NOT_ON[at]?.includes(system) ? undefined : WARN_AFTER_BODY[at]
  const linkKey = page.link && LINK_LABELS[page.link] ? page.link : undefined
  const href = linkKey ? safeUrl(links[linkKey as keyof InstallLinksView]) : null
  const releases = page.id === 'download' && way === 'minipc' ? safeUrl(links.installer_releases) : null
  // No picture on a system the page was not tried on: we have not seen that screen.
  const shot = !untried && isShotId(page.shot) ? page.shot : undefined

  return (
    <section className="block way-page" aria-labelledby="i-page">
      <PageHeading n={n} id="i-page" text={t(texts.title)} />
      {untried && (
        <div className="notice notice-info">
          <div className="notice-body">
            <p>{t(untried)}</p>
          </div>
        </div>
      )}
      {before && (
        <div className="notice notice-warn">
          <div className="notice-body">
            <p className="notice-title">{t(before)}</p>
          </div>
        </div>
      )}
      {extras.filter((x) => x.first).map((x) => <p key={x.key}>{t(x.key)}</p>)}
      {!BODY_NOT_ON[at]?.includes(system) && <p>{t(texts.body)}</p>}
      {extras.filter((x) => !x.first).map((x) => <p key={x.key}>{t(x.key)}</p>)}
      {after && (
        <div className="notice notice-warn">
          <div className="notice-body">
            <p className="notice-title">{t(after)}</p>
          </div>
        </div>
      )}
      {linkKey && (
        <div className="actions start">
          {href ? (
            <a className="btn" href={href} target="_blank" rel="noopener noreferrer">
              {linkKey === 'installer_download' ? <Download /> : <External />}
              {t(LINK_LABELS[linkKey], { version: links.installer_version ?? '' })}
              <span className="sr-only">{t('ui.common.opens_new_tab')}</span>
            </a>
          ) : (
            <p className="field-hint">{t('ui.common.link_missing')}</p>
          )}
        </div>
      )}
      {releases && <SentenceWithLink textKey="ui.install.minipc.download.releases" param="releases" url={releases} />}
      {shot && <Shot id={shot} />}
      {page.id === 'download' && way === 'minipc' && (
        <Fold title={t('ui.common.details')}>
          <p>{t('ui.install.minipc.download.probes')}</p>
        </Fold>
      )}
      <Different textKey={texts.different} />
    </section>
  )
}
