// "Try it with your assistant": the guided last part of the setup. One card at a
// time, one assistant at a time: quit and open the app again, (Full helper only)
// open the working folder in it, a sentence to copy, what a good answer looks
// like, then "It worked" or "It did not". Nothing here blocks Finish.
import { useContext, useMemo, useState } from 'react'
import type { TryState } from './tryState.ts'
import type { AssistantId, JournalEntry } from '../api/types.ts'
import { WizardContext, useApi } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useReveal } from '../reveal.ts'
import { useCall } from '../useCall.ts'
import ErrorNotice from './ErrorNotice.tsx'
import Fold from './Fold.tsx'
import { Check, Spinner } from './Icons.tsx'

export type Level = 'control' | 'full'

interface Props {
  /** The assistants this program connected and did not undo, in the wizard's order. */
  ids: AssistantId[]
  level: Level
  /** The working folder (Full helper only; "" when it is not known). */
  folder: string
  entries: JournalEntry[]
  /** Called after "It worked" was recorded: the journal is read again. */
  onRecorded: () => void
  /** Which card is shown, held by the page (useTryCards), so the page knows in the same render whether
   * the card's "It worked" is its main button: there is never a moment with two. */
  tries: TryState
  /** "It worked" is the page's main button. The page turns it on one render after the card came, once its
   * own main button is a plain one (TryState.cardShown), so no moment shows two. Left out: main. */
  main?: boolean
}

interface CardProps {
  id: AssistantId
  index: number
  total: number
  level: Level
  folder: string
  onWorked: () => void
  onLater: () => void
  main: boolean
}

/** One assistant's card. The page gives it a key per assistant, so what it keeps (the open list of causes, the copy messages) starts fresh for each. */
function TryCard({ id, index, total, level, folder, onWorked, onLater, main }: CardProps) {
  const { t, has } = useI18n()
  const client = useApi()
  const wizard = useContext(WizardContext)
  const record = useCall()
  const showFolder = useCall()
  const [causes, setCauses] = useState(false)
  const [copied, setCopied] = useState<'no' | 'yes' | 'failed'>('no')
  const [detailsCopied, setDetailsCopied] = useState<'no' | 'yes' | 'failed'>('no')
  const [block, setBlock] = useState('')
  const causesRef = useReveal<HTMLDivElement>(causes ? id : null)
  const name = t(`ui.assistant.${id}.name`)
  const full = level === 'full'
  const say = t(full ? 'ui.try.say.full' : 'ui.try.say.control')
  const n = (base: number) => (full ? base + 1 : base)
  const folderText = has(`ui.try.folder.${id}`) ? t(`ui.try.folder.${id}`, { folder: folder || t('ui.try.folder.unknown') }) : ''

  const copy = async () => {
    try {
      await navigator.clipboard.writeText(say)
      setCopied('yes')
    } catch {
      setCopied('failed')
    }
  }
  const copyDetails = async () => {
    const text = [
      t('ui.try.copy_line.assistant', { name }),
      t('ui.try.copy_line.level', { level: t(`ui.try.level.${level}`) }),
      t('ui.try.copy_line.what'),
      t('ui.common.copy_line.version', { version: wizard?.catalog.version || '-' }),
      t('ui.common.copy_line.time', { time: new Date().toISOString() }),
      ...(wizard?.catalog.log_file ? [t('ui.common.copy_line.logfile', { path: wizard.catalog.log_file })] : []),
    ].join('\n')
    setBlock(text)
    try {
      await navigator.clipboard.writeText(text)
      setDetailsCopied('yes')
    } catch {
      setDetailsCopied('failed')
    }
  }
  const worked = async () => {
    const r = await record.run(() => client.assistantTried(id))
    if (r !== undefined) onWorked()
  }

  return (
    <article className="try-card" data-assistant={id} aria-label={name}>
      {total > 1 && <p className="field-hint">{t('ui.try.progress', { name, n: index + 1, total })}</p>}
      {id === 'antigravity' && <p className="is-emph">{t('ui.assistant.antigravity.is_google')}</p>}

      <h3>{t('ui.try.step1.title', { name })}</h3>
      <p>{t(`ui.assistant.${id}.restart`)}</p>

      {full && (
        <>
          <h3>{t('ui.try.step2.title', { name })}</h3>
          <p>{folderText}</p>
          <div className="actions start">
            <button type="button" className="btn small" disabled={showFolder.busy} onClick={() => void showFolder.run(() => client.openFolder())}>
              {showFolder.busy && <Spinner />}
              {t('ui.try.show_folder')}
            </button>
          </div>
          <ErrorNotice error={showFolder.error} onRetry={() => void showFolder.run(() => client.openFolder())} />
        </>
      )}

      <h3>{t('ui.try.step3.title', { n: n(2) })}</h3>
      <blockquote className="try-say">{say}</blockquote>
      <div className="actions start">
        <button type="button" className="btn small" onClick={() => void copy()}>
          {t('ui.try.copy')}
        </button>
      </div>
      <p role="status" aria-live="polite">
        {copied === 'yes' && t('ui.try.copied')}
        {copied === 'failed' && t('ui.try.copy_failed')}
      </p>

      <Fold title={t('ui.try.details')} className="try-details">
        <p>{t('ui.try.step1.why')}</p>
        {full && <p>{t('ui.try.step2.why')}</p>}
        {full && <p>{t('ui.try.show_folder_hint')}</p>}
        <p>{t('ui.try.step3.hint', { name })}</p>
        <h3>{t('ui.try.step4.title', { n: n(3) })}</h3>
        <ul className="plain-points">
          <li>{t(`ui.try.good.${level}.1`)}</li>
          <li>{t(`ui.try.good.${level}.2`)}</li>
        </ul>
        <p>{t('ui.try.permission')}</p>
        <p>{t('ui.done.expect_asks')}</p>
        {full && <p>{t('ui.done.expect_trust')}</p>}
      </Fold>

      <div className="actions start try-verdict">
        <button type="button" className={main ? 'btn primary' : 'btn'} disabled={record.busy} onClick={() => void worked()}>
          {record.busy ? <Spinner /> : <Check />}
          {t('ui.try.worked')}
        </button>
        <button type="button" className="btn" onClick={() => setCauses(true)}>
          {t('ui.try.failed')}
        </button>
        <button type="button" className="link-button" onClick={onLater}>
          {t('ui.try.skip')}
        </button>
      </div>
      <ErrorNotice error={record.error} onRetry={() => void worked()} />

      {causes && (
        <div className="try-causes" ref={causesRef}>
          <h3>{t('ui.try.cause.heading')}</h3>
          <ul className="plain-points">
            <li>{t('ui.try.cause.quit', { name })}</li>
            {full && <li>{t('ui.try.cause.folder', { name })}</li>}
            {id === 'antigravity' && <li>{t('ui.try.cause.gemini')}</li>}
            {id === 'codex' && full && <li>{t('ui.try.cause.box')}</li>}
            <li>{t('ui.try.cause.noconn')}</li>
          </ul>
          <div className="actions start">
            <button type="button" className="btn small" onClick={() => setCauses(false)}>
              {t('ui.try.restart')}
            </button>
            <button type="button" className="link-button" onClick={() => void copyDetails()}>
              {t('ui.common.copy_details')}
            </button>
          </div>
          <p role="status" aria-live="polite">
            {detailsCopied === 'yes' && t('ui.common.copy_done')}
            {detailsCopied === 'failed' && t('ui.common.copy_failed')}
          </p>
          {detailsCopied === 'failed' && <textarea className="copy-block" aria-label={t('ui.common.copy_box_label')} readOnly rows={5} value={block} onFocus={(e) => e.currentTarget.select()} />}
        </div>
      )}
    </article>
  )
}

export default function TryCards({ ids, level, folder, entries, onRecorded, tries, main = true }: Props) {
  const { t, lang } = useI18n()
  const triedBefore = useMemo(() => {
    const m = new Map<string, string>()
    for (const e of entries) if (e.kind === 'tried' && !e.undone) m.set(e.params.assistant_id ?? e.target, e.time)
    return m
  }, [entries])
  const { status, setStatus, setCurrent, statusOf, shown } = tries
  const workedRef = useReveal<HTMLParagraphElement>(shown && status[shown] === 'worked' ? shown : null)

  if (ids.length === 0) return null
  const name = (id: string) => t(`ui.assistant.${id}.name`)
  const dateOf = (iso?: string) => {
    const d = iso ? new Date(iso) : null
    return d && !Number.isNaN(d.getTime()) ? new Intl.DateTimeFormat(lang, { dateStyle: 'long' }).format(d) : ''
  }
  const next = (from: string) => {
    const i = ids.indexOf(from as AssistantId)
    const rest = [...ids.slice(i + 1), ...ids.slice(0, i)].find((id) => statusOf(id) === 'pending')
    setCurrent(rest ?? null)
  }
  const again = (id: string) => {
    setStatus((s) => ({ ...s, [id]: 'pending' }))
    setCurrent(id)
  }

  return (
    <section className="block try-cards" aria-labelledby="d-guide">
      <h2 id="d-guide">{t('ui.try.heading')}</h2>
      <p>{t('ui.try.intro')}</p>

      {ids.length > 1 && <ol className="try-chips">
        {ids.map((id) => {
          const st = id === shown && statusOf(id) === 'pending' ? 'current' : statusOf(id) === 'worked' ? 'worked' : 'later'
          return (
            <li key={id} data-assistant={id} className={`try-chip is-${st}`}>
              <strong>{name(id)}</strong> <span className="tag">{t(`ui.try.chip.${st}`)}</span>
            </li>
          )
        })}
      </ol>}

      {ids
        .filter((id) => statusOf(id) === 'worked' && id !== shown)
        .map((id) => (
          <p key={id} className="field-hint try-quiet" data-assistant={id}>
            <Check /> {t('ui.try.tried_line', { name: name(id), date: dateOf(triedBefore.get(id)) })}{' '}
            <button type="button" className="link-button" onClick={() => again(id)}>
              {t('ui.try.again')}
            </button>
          </p>
        ))}

      {shown && statusOf(shown) !== 'worked' && (
        <TryCard
          key={shown}
          id={shown as AssistantId}
          index={ids.indexOf(shown as AssistantId)}
          total={ids.length}
          level={level}
          folder={folder}
          onWorked={() => {
            setStatus((s) => ({ ...s, [shown]: 'worked' }))
            setCurrent(shown)
            onRecorded()
          }}
          onLater={() => {
            setStatus((s) => ({ ...s, [shown]: 'later' }))
            next(shown)
          }}
          main={main}
        />
      )}

      {shown && statusOf(shown) === 'worked' && (
        <div className="try-done-card is-worked" data-assistant={shown}>
          <p ref={workedRef} role="status">
            <Check /> {t('ui.try.worked_line', { name: name(shown) })}
          </p>
          {ids.some((id) => id !== shown && statusOf(id) === 'pending') && (
            <div className="actions start">
              <button type="button" className="btn small" onClick={() => next(shown)}>
                {t('ui.try.next')}
              </button>
            </div>
          )}
        </div>
      )}

      {!shown && <p className="field-hint">{t('ui.try.all_done')}</p>}
    </section>
  )
}
