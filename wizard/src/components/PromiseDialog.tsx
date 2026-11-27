// "What this program sends and stores": the promise in four lines and the two
// complete lists, opened over the wizard without losing the person's place.
// Keyboard and screen readers: focus moves into the dialog, Tab stays inside,
// Escape closes it, and focus returns to what opened it.
import { useEffect, useRef, useState } from 'react'
import type { ApiError } from '../api/client.ts'
import type { PromiseFile, PromiseItem, PromiseView } from '../api/types.ts'
import { useWizard, useApi } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { focusables, windowKey } from '../promise.ts'
import { toApiError } from '../useCall.ts'
import OriginLink from './OriginLink.tsx'
import { Cross } from './Icons.tsx'

function Fact({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </>
  )
}

function Hosts({ hosts }: { hosts: string[] }) {
  return (
    <>
      {hosts.map((h, i) => (
        <span key={h}>
          {i > 0 && ', '}
          <code>{h}</code>
        </span>
      ))}
    </>
  )
}

function Destinations({ list }: { list: PromiseItem[] }) {
  const { t } = useI18n()
  return (
    <>
      {list.map((d) => (
        <section key={d.id} className="promise-card" aria-labelledby={`pd-${d.id}`}>
          <h4 id={`pd-${d.id}`}>{t(`ui.promise.dest.${d.id}.name`)}</h4>
          <dl>
            <Fact label={t('ui.promise.label.who')}>{t(`ui.promise.dest.${d.id}.who`)}</Fact>
            {d.hosts.length > 0 && (
              <Fact label={t('ui.promise.label.address')}>
                <Hosts hosts={d.hosts} />
              </Fact>
            )}
            <Fact label={t('ui.promise.label.when')}>{t(`ui.promise.dest.${d.id}.when`)}</Fact>
            <Fact label={t('ui.promise.label.sent')}>{t(`ui.promise.dest.${d.id}.sent`)}</Fact>
            <Fact label={t('ui.promise.label.never')}>{t(`ui.promise.dest.${d.id}.never`)}</Fact>
          </dl>
        </section>
      ))}
    </>
  )
}

function Files({ list }: { list: PromiseFile[] }) {
  const { t } = useI18n()
  return (
    <>
      {list.map((f) => (
        <section key={f.id} className="promise-card" aria-labelledby={`pf-${f.id}`}>
          <h4 id={`pf-${f.id}`}>{t(`ui.promise.file.${f.id}.name`)}</h4>
          <dl>
            <Fact label={t('ui.promise.label.paths')}>
              {f.paths.length === 0 ? (
                t('ui.promise.saves.not_here')
              ) : (
                <ul className="promise-paths">
                  {f.paths.map((p) => (
                    <li key={p}>
                      <code>{p}</code>
                    </li>
                  ))}
                </ul>
              )}
            </Fact>
            {f.paths.length > 0 && (
              <>
                <Fact label={t('ui.promise.label.what')}>{t(`ui.promise.file.${f.id}.what`)}</Fact>
                <Fact label={t('ui.promise.label.secret')}>
                  <span className={f.secret === 'no' ? undefined : 'promise-secret'}>{t(`ui.promise.secret.${f.secret}`)}</span>
                </Fact>
                <Fact label={t('ui.promise.label.undo')}>{t(`ui.promise.file.${f.id}.undo`)}</Fact>
              </>
            )}
          </dl>
        </section>
      ))}
    </>
  )
}

function WindowSection({ view, shell }: { view: PromiseView; shell: string }) {
  const { t } = useI18n()
  const sys = windowKey(view.system)
  const w = view.window
  return (
    <section aria-labelledby="pw-heading" className="promise-section">
      <h3 id="pw-heading">{t('ui.promise.window.heading')}</h3>
      {shell !== 'window' && <p>{t('ui.promise.window.in_browser')}</p>}
      {sys === 'windows' && <p>{t('ui.promise.window.windows', { date: w.date })}</p>}
      {sys === 'darwin' && <p>{t('ui.promise.window.darwin')}</p>}
      {sys === 'linux' && <p>{t('ui.promise.window.linux')}</p>}
      {w.items.length > 0 && (
        <ul className="promise-measured">
          {w.items.map((it) => (
            <li key={it.id}>
              <span>{it.what}</span>
              {it.host && (
                <>
                  {' '}
                  <code>{it.host}</code>
                </>
              )}
              <br />
              <strong>{t('ui.promise.window.result')}:</strong> {it.result}
            </li>
          ))}
        </ul>
      )}
      {sys === 'windows' && <p>{t('ui.promise.window.windows_after')}</p>}
      {sys !== 'linux' && <p>{t('ui.promise.window.avoid')}</p>}
    </section>
  )
}

export default function PromiseDialog({ onClose }: { onClose: () => void }) {
  const { t } = useI18n()
  const client = useApi()
  const { catalog } = useWizard()
  const [view, setView] = useState<PromiseView | null>(null)
  const [error, setError] = useState<ApiError | null>(null)
  const panel = useRef<HTMLDivElement>(null)
  const title = useRef<HTMLHeadingElement>(null)
  const lang = catalog.lang

  useEffect(() => {
    let live = true
    client.getPromise(lang).then(
      (v) => live && setView(v),
      (e: unknown) => live && setError(toApiError(e)),
    )
    return () => {
      live = false
    }
  }, [client, lang])

  // Focus goes into the dialog when it opens and back to what opened it when it closes.
  useEffect(() => {
    const opener = document.activeElement instanceof HTMLElement ? document.activeElement : null
    title.current?.focus()
    return () => {
      if (opener && opener.isConnected) opener.focus()
    }
  }, [])

  // Keys are handled on the document while the dialog is open, so Escape and the Tab cycle work
  // wherever focus is, also after a click on plain text in the panel (focus is then on the body).
  useEffect(() => {
    const onKeyDown = (e: KeyboardEvent) => {
      if (e.key === 'Escape') {
        e.preventDefault()
        onClose()
        return
      }
      if (e.key !== 'Tab' || !panel.current) return
      const items = focusables(panel.current)
      if (items.length === 0) return
      const first = items[0]
      const last = items[items.length - 1]
      const at = document.activeElement
      const inside = at instanceof Node && panel.current.contains(at)
      if (!inside) {
        e.preventDefault()
        ;(e.shiftKey ? last : first).focus()
      } else if (e.shiftKey && (at === first || at === title.current || at === panel.current)) {
        e.preventDefault()
        last.focus()
      } else if (!e.shiftKey && (at === last || at === panel.current)) {
        e.preventDefault()
        first.focus()
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [onClose])

  return (
    <div className="promise-overlay">
      <div ref={panel} className="promise-panel" role="dialog" aria-modal="true" aria-labelledby="promise-title" tabIndex={-1}>
        <header className="promise-head">
          <h2 id="promise-title" tabIndex={-1} ref={title}>
            {t('ui.promise.title')}
          </h2>
          <button type="button" className="btn small" onClick={onClose} aria-label={t('ui.promise.close_label')}>
            <Cross aria-hidden="true" />
            {t('ui.promise.close')}
          </button>
        </header>
        <div className="promise-body">
          <p className="lead">{t('ui.promise.lead')}</p>
          <ul className="promise-lines">
            {['l1', 'l2', 'l3', 'l4'].map((k) => (
              <li key={k}>{t(`ui.promise.${k}`)}</li>
            ))}
          </ul>
          <h3 className="promise-sub">{t('ui.promise.top.heading')}</h3>
          <ol className="promise-top">
            {['1', '2', '3'].map((k) => (
              <li key={k}>{t(`ui.promise.top.${k}`)}</li>
            ))}
          </ol>
          <section className="promise-section">
            <p>
              {t('ui.promise.origin.text')} {t('ui.promise.origin.click')}
            </p>
            <OriginLink />
          </section>
          {!view && !error && <p role="status">{t('ui.promise.loading')}</p>}
          {error && <p role="alert">{t('ui.promise.failed')}</p>}
          {view && (
            <>
              <section aria-labelledby="pc-heading" className="promise-section">
                <h3 id="pc-heading">{t('ui.promise.connects.heading')}</h3>
                <p>{t('ui.promise.connects.intro')}</p>
                <Destinations list={view.destinations} />
                <h4 className="promise-sub">{t('ui.promise.links.heading')}</h4>
                <p>{t('ui.promise.links.intro')}</p>
                {view.links.map((l) => (
                  <section key={l.id} className="promise-card" aria-labelledby={`pl-${l.id}`}>
                    <h5 id={`pl-${l.id}`}>{t(`ui.promise.link.${l.id}.name`)}</h5>
                    <dl>
                      <Fact label={t('ui.promise.label.what_it_is')}>{t(`ui.promise.link.${l.id}.who`)}</Fact>
                      {l.hosts.length > 0 && (
                        <Fact label={t('ui.promise.label.address')}>
                          <Hosts hosts={l.hosts} />
                        </Fact>
                      )}
                      <Fact label={t('ui.promise.label.when')}>{t(`ui.promise.link.${l.id}.when`)}</Fact>
                    </dl>
                  </section>
                ))}
                <h4 className="promise-sub">{t('ui.promise.handed.heading')}</h4>
                <p>{t('ui.promise.handed.intro')}</p>
                {view.handed_over.map((h) => (
                  <section key={h.id} className="promise-card" aria-labelledby={`ph-${h.id}`}>
                    <h5 id={`ph-${h.id}`}>{t(`ui.promise.handed.${h.id}.who`)}</h5>
                    <p>{t(`ui.promise.handed.${h.id}.what`)}</p>
                  </section>
                ))}
              </section>

              <section aria-labelledby="pa-heading" className="promise-section">
                <h3 id="pa-heading">{t('ui.promise.asks.heading')}</h3>
                <p>{t('ui.promise.asks.intro')}</p>
                {view.asks.map((a) => (
                  <section key={a.id} className="promise-card" aria-labelledby={`pa-${a.id}`}>
                    <h4 id={`pa-${a.id}`}>{t(`ui.promise.asks.${a.id}.name`)}</h4>
                    <p>{t(`ui.promise.asks.${a.id}.what`)}</p>
                    {a.level === 'full' && <p className="field-hint">{t('ui.promise.asks.level_full')}</p>}
                  </section>
                ))}
              </section>

              <section aria-labelledby="ps-heading" className="promise-section">
                <h3 id="ps-heading">{t('ui.promise.saves.heading')}</h3>
                <p>{t('ui.promise.saves.intro')}</p>
                <p className="field-hint">{t('ui.promise.saves.dated')}</p>
                <h4 className="promise-sub">{t('ui.promise.saves.program')}</h4>
                <Files list={view.files.filter((f) => f.group === 'program')} />
                <h4 className="promise-sub">{t('ui.promise.saves.change')}</h4>
                <Files list={view.files.filter((f) => f.group === 'change')} />
                <h4 className="promise-sub">{t('ui.promise.kept.heading')}</h4>
                <p>{t('ui.promise.kept.intro')}</p>
                {view.kept.map((k) => (
                  <section key={k.id} className="promise-card" aria-labelledby={`pk-${k.id}`}>
                    <h5 id={`pk-${k.id}`}>{t(`ui.promise.kept.${k.id}.name`)}</h5>
                    <dl>
                      {k.names.length > 0 && (
                        <Fact label={t('ui.promise.label.keys')}>
                          <Hosts hosts={k.names} />
                        </Fact>
                      )}
                      <Fact label={t('ui.promise.label.what')}>{t(`ui.promise.kept.${k.id}.what`)}</Fact>
                      <Fact label={t('ui.promise.label.goes')}>{t(`ui.promise.kept.${k.id}.goes`)}</Fact>
                    </dl>
                  </section>
                ))}
                <h4 className="promise-sub">{t('ui.promise.outside.heading')}</h4>
                <ul>
                  {view.outside.map((o) => (
                    <li key={o}>{t(`ui.promise.outside.${o}`)}</li>
                  ))}
                </ul>
              </section>

              <WindowSection view={view} shell={catalog.shell} />

              <section aria-labelledby="pk-heading" className="promise-section">
                <h3 id="pk-heading">{t('ui.promise.check.heading')}</h3>
                <ol>
                  <li>{t('ui.promise.check.1')}</li>
                  <li>{t('ui.promise.check.2')}</li>
                  <li>{t('ui.promise.check.2b')}</li>
                  <li>{t('ui.promise.check.5')}</li>
                  <li>{view.log_file ? t('ui.promise.check.3', { log: view.log_file }) : t('ui.promise.check.3_nolog')}</li>
                  <li>{t('ui.promise.check.4')}</li>
                </ol>
              </section>
            </>
          )}
        </div>
      </div>
    </div>
  )
}
