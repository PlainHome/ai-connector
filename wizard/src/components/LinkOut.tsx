// A link out of the wizard: always a new tab, always with a sentence that says
// what the user will see there and what to do. Links into Home Assistant come
// only from State.links, by name.
import type { ReactNode } from 'react'
import { useWizard } from '../context.ts'
import { useI18n, type Params } from '../i18n.ts'
import { safeUrl } from '../url.ts'
import { External } from './Icons.tsx'

interface Props {
  /** Name in State.links. */
  link?: string
  /** A URL from the engine that is not in State.links (download pages, problem links). */
  href?: string
  titleKey: string
  /** Left out when the sentence about the link sits elsewhere (behind "Details"). */
  descKey?: string
  params?: Params
  children?: ReactNode
}

export default function LinkOut({ link, href, titleKey, descKey, params, children }: Props) {
  const { t } = useI18n()
  const { state } = useWizard()
  const url = safeUrl(href ?? (link ? state.links[link] : undefined))
  return (
    <div className="linkout">
      <External className="linkout-icon" />
      <div className="linkout-body">
        {url ? (
          <a className="linkout-title" href={url} target="_blank" rel="noopener noreferrer">
            {t(titleKey, params)}
            <span className="sr-only">{t('ui.common.opens_new_tab')}</span>
          </a>
        ) : (
          <p className="linkout-title">{t(titleKey, params)}</p>
        )}
        {descKey && <p className="linkout-desc">{t(descKey, params)}</p>}
        {!url && <p className="linkout-desc">{t('ui.common.link_missing')}</p>}
        {children}
      </div>
    </div>
  )
}
