// The first page of the install step: three ways to install Home Assistant, in the order of the data
// (Raspberry Pi, mini PC, virtual machine). A way marked advanced says so on its card.
import type { ReactNode } from 'react'
import type { InstallWay, InstallWayId } from '../../api/types.ts'
import StepFrame from '../../components/StepFrame.tsx'
import { useI18n } from '../../i18n.ts'
import { PAGE_HEADING_ATTR, useFocusOnMove } from './focus.ts'
import { WAY_TEXTS, isWayId } from './texts.ts'

interface Props {
  ways: InstallWay[]
  onChoose: (way: InstallWayId) => void
  footer: ReactNode
  notice: ReactNode
  /** True once the person has moved: then the heading takes the focus. */
  moved: { current: boolean }
}

export default function Chooser({ ways, onChoose, footer, notice, moved }: Props) {
  const { t } = useI18n()
  useFocusOnMove('chooser', moved)
  return (
    <StepFrame lead={<p>{t('ui.install.lead')}</p>} hideNext>
      {notice}
      <section className="block" aria-labelledby="i-way">
        <h2 id="i-way" tabIndex={-1} {...{ [PAGE_HEADING_ATTR]: '' }}>{t('ui.install.way.heading')}</h2>
        <ul className="choice-list">
          {ways.map((w) => {
            if (!isWayId(w.id)) return null
            const id = w.id
            const texts = WAY_TEXTS[id]
            return (
              <li key={w.id}>
                <button type="button" className="choice is-pickable way-card" onClick={() => onChoose(id)}>
                  <span className="choice-text">
                    <span className="choice-title">
                      {t(texts.title)}
                      {w.advanced && <span className="tag">{t('ui.install.way.advanced')}</span>}
                    </span>
                    <span className="choice-sub">{t(texts.short)}</span>
                  </span>
                </button>
              </li>
            )
          })}
        </ul>
      </section>
      {footer}
    </StepFrame>
  )
}
