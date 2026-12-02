// The Raspberry Pi way: one page, four parts that open in turn: what you need, Raspberry Pi Imager, the
// card is written, and the program looking for the new Home Assistant. The program never writes a disk:
// the Imager does, with a list that offers only Home Assistant OS. The part is the way's page in the
// engine (page 0 is part 1), so a restart of the program keeps it.
import type { ReactNode } from 'react'
import { useState } from 'react'
import type { InstallView } from '../../api/types.ts'
import ErrorNotice from '../../components/ErrorNotice.tsx'
import Fold from '../../components/Fold.tsx'
import { Check, Download, Refresh, Spinner } from '../../components/Icons.tsx'
import StepFrame from '../../components/StepFrame.tsx'
import { useApi } from '../../context.ts'
import { useI18n } from '../../i18n.ts'
import { safeUrl } from '../../url.ts'
import type { Call } from '../../useCall.ts'
import { useCall } from '../../useCall.ts'
import Watch from './Watch.tsx'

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

interface Props {
  /** The way's page in the engine: 0 to 3. */
  page: number
  info: InstallView | null
  setInfo: (v: InstallView) => void
  /** Reads the install view again ("check again"). */
  read: () => void
  view: Call
  onMove: (page: number) => void
  /** The buttons under every part: "Choose another way", "I already have Home Assistant". */
  footer: ReactNode
  /** The note shown when the place could not be saved. */
  notice: ReactNode
}

export default function PiWay({ page, info, setInfo, read, view, onMove, footer, notice }: Props) {
  const { t } = useI18n()
  const client = useApi()
  const open = useCall()
  const [opened, setOpened] = useState(false)
  const part = Math.min(Math.max(page, 0), 3) + 1
  const setPart = (n: number) => onMove(n - 1)

  const openImager = () =>
    open.run(async () => {
      const r = await client.installOpen()
      setInfo(r)
      setOpened(true)
    })

  const imager = info?.imager
  const download = safeUrl(imager?.download_url)
  const pageUrl = safeUrl(imager?.page_url)
  const missing = !!imager && !imager.installed
  const running = !!imager && imager.installed && imager.running && !opened

  return (
    <StepFrame lead={<p>{t('ui.install.lead')}</p>} hideNext>
      {notice}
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
          <ErrorNotice error={view.error} onRetry={read} readOnly />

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
                <button type="button" className="btn" onClick={read} disabled={view.busy}>
                  <Refresh />
                  {t('ui.install.installed_check')}
                </button>
              </div>
              {pageUrl && (
                <p className="field-hint">
                  <a href={pageUrl} target="_blank" rel="noopener noreferrer">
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
                <button type="button" className="btn small" onClick={read} disabled={view.busy}>
                  <Refresh />
                  {t('ui.common.check_again')}
                </button>
              </div>
            </div>
          )}

          {imager?.installed && !running && part <= 3 && (
            <>
              {part === 2 && !opened && <p>{t('ui.install.imager_ready')}</p>}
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
              <ErrorNotice error={open.error} onRetry={open.error?.error === 'engine.imager_missing' ? read : () => void openImager()} readOnly />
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
          <Watch way="pi" />
        </section>
      )}

      {footer}
    </StepFrame>
  )
}
