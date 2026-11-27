// Choose the AI assistants to connect. Each assistant is a desktop app made by
// its maker, so a card says what it is, what it costs (from the maker's own
// pages, with the day they were read), whether it is on this computer, and how
// to get an account. "Get" opens the maker's download page; the page then
// looks again by itself every few seconds while it is visible, like the
// install step does for the Raspberry Pi Imager. The program installs nothing.
import { useCallback, useEffect, useRef, useState } from 'react'
import type { Assistant, AssistantId } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import Fold from '../components/Fold.tsx'
import { Download, Refresh, Spinner } from '../components/Icons.tsx'
import LinkOut from '../components/LinkOut.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { useApi, useWizard, type Choices } from '../context.ts'
import { costKey, defaultChoice, selectable } from '../assistants.ts'
import { useI18n } from '../i18n.ts'
import { safeUrl } from '../url.ts'
import { markPicked, pickedBefore } from '../picks.ts'
import { useCall } from '../useCall.ts'

export const POLL_MS = 5_000
/** The look-again loop gives up after this long; the Check again button stays. */
export const MAX_WATCH_MS = 10 * 60_000

function toggle(list: AssistantId[], id: AssistantId, on: boolean): AssistantId[] {
  return on ? [...list.filter((x) => x !== id), id] : list.filter((x) => x !== id)
}

interface CardProps {
  a: Assistant
  choices: Choices
  setChoices: (c: Choices) => void
  watching: boolean
  onGet: (id: AssistantId) => void
}

function Card({ a, choices, setChoices, watching, onGet }: CardProps) {
  const { t, has } = useI18n()
  const client = useApi()
  const open = useCall()
  const name = t(`ui.assistant.${a.id}.name`)
  const picked = choices.assistants.includes(a.id)
  const pickable = selectable(a)
  // Only the app itself counts as "on this computer": a leftover settings folder or a tool alone does not.
  const hasApp = a.found === 'app'
  const download = safeUrl(a.download_url)
  const maker = a.maker
  const id = `asst-${a.id}`
  const titleId = `${id}-name`
  const useKey = `ui.assistant.${a.id}.use`

  return (
    <li
      className={`choice assistant-card ${pickable ? 'is-pickable' : 'is-muted'}${picked && pickable ? ' is-picked' : ''}`}
      data-assistant={a.id}
      role="group"
      aria-labelledby={titleId}
    >
      {pickable && (
        <input
          type="checkbox"
          id={id}
          aria-labelledby={titleId}
          checked={picked}
          onChange={(e) => setChoices({ ...choices, assistants: toggle(choices.assistants, a.id, e.target.checked) })}
        />
      )}
      <div className="choice-text">
        {pickable ? (
          <label htmlFor={id} id={titleId} className="choice-title">
            {name}
          </label>
        ) : (
          <span id={titleId} className="choice-title">
            {name}
          </span>
        )}
        {a.entry === 'ours' && <span className="tag tag-ok">{t('ui.assistants.connected_before')}</span>}
        {a.entry === 'foreign' && <span className="tag">{t('ui.assistants.foreign_tag')}</span>}
        <p className="choice-sub">{t(a.description_key)}</p>
        {a.id === 'antigravity' && <p className="choice-sub is-emph">{t('ui.assistant.antigravity.is_google')}</p>}

        <p className="assistant-cost-line">{t(costKey(a), { plan: a.plan.smallest_plan ?? '' })}</p>

        <div className="assistant-state" aria-live="polite">
          <p className={`install-state ${hasApp ? 'install-state-ready' : 'install-state-preparing'}`}>
            {t(hasApp ? 'ui.assistants.on_computer' : 'ui.assistants.not_yet')}
          </p>
          {a.installed && !a.supported && <p className="field-hint">{t('ui.assistants.not_supported')}</p>}
          {a.found === 'cli' && <p className="field-hint">{t('ui.assistants.found.cli')}</p>}
          {a.found === 'settings' && <p className="field-hint">{t('ui.assistants.found.settings')}</p>}
          {!hasApp && download && (
            <div className="actions start">
              <a className="btn small" href={download} target="_blank" rel="noopener noreferrer" onClick={() => onGet(a.id)}>
                <Download />
                {t('ui.assistants.get', { name })}
                <span className="sr-only">{t('ui.common.opens_new_tab')}</span>
              </a>
            </div>
          )}
          {watching && !hasApp && (
            <p className="field-hint" role="status">
              <Spinner /> {t('ui.assistants.watching')}
            </p>
          )}
        </div>

        <Fold title={t('ui.assistants.card_details')} className="assistant-fold">
          <div className="assistant-cost">
            <p className="field-hint">
              {t('ui.assistants.cost.checked', { date: a.plan.checked })}. {t(a.plan.note_key)}
            </p>
            <LinkOut href={a.price_url} titleKey="ui.assistants.cost.link" descKey="ui.assistants.cost.link_desc" params={{ maker }} />
          </div>
          {!hasApp && <p className="field-hint">{t('ui.assistants.get_desc', { name, maker })}</p>}
        <div className="assistant-account">
          <p className="assistant-account-head">{t('ui.assistants.account_heading')}</p>
          <ol className="seq">
            <li>{t('ui.assistants.account.1', { maker })}</li>
            <li>{t('ui.assistants.account.2', { name })}</li>
          </ol>
          <LinkOut href={a.sign_up_url} titleKey="ui.assistants.account_link" descKey="ui.assistants.account_link_desc" params={{ maker }} />
          {hasApp && (
            <div className="actions start">
              <button type="button" className="btn small" onClick={() => void open.run(async () => void (await client.openAssistant(a.id)))} disabled={open.busy}>
                {open.busy && <Spinner />}
                {t('ui.assistants.open', { name })}
              </button>
              <p className="field-hint">{t('ui.assistants.open_desc')}</p>
            </div>
          )}
          <ErrorNotice error={open.error} readOnly />
        </div>

        </Fold>

        {pickable && picked && has(useKey) && <p className="assistant-use">{t(useKey)}</p>}
        {a.entry === 'foreign' && picked && pickable && (
          <div className="foreign">
            <p>{t('ui.assistants.foreign', { name })}</p>
            <label className="check-line">
              <input
                type="checkbox"
                checked={choices.replaceForeign.includes(a.id)}
                onChange={(e) => setChoices({ ...choices, replaceForeign: toggle(choices.replaceForeign, a.id, e.target.checked) })}
              />
              <span>{t('ui.assistants.replace_foreign')}</span>
            </label>
          </div>
        )}
        {a.config_path && (
          <details className="assistant-details">
            <summary>{t('ui.assistants.details')}</summary>
            <p className="choice-sub">{t('ui.assistants.config_path', { path: a.config_path })}</p>
          </details>
        )}
      </div>
    </li>
  )
}

export default function Assistants() {
  const { t } = useI18n()
  const client = useApi()
  const { choices, setChoices, state } = useWizard()
  // Picks live only in this page; after a reload they are gone. Say so once, but only when picks were
  // really made in this session (after a restart of the program the step may be done from an earlier run
  // and nothing was lost).
  const [reloaded] = useState(() => state.steps.assistants === 'done' && choices.assistants.length === 0 && pickedBefore())
  useEffect(() => {
    if (choices.assistants.length > 0) markPicked()
  }, [choices.assistants])
  const call = useCall()
  const [list, setList] = useState<Assistant[] | null>(null)
  // Assistants whose "Get" link was clicked: the page looks again for them by itself.
  const [watching, setWatching] = useState<AssistantId[]>([])

  const choicesRef = useRef(choices)
  const setChoicesRef = useRef(setChoices)
  const watchedRef = useRef<AssistantId[]>([])
  // The look-again loop reads the latest values through refs, written after each render.
  useEffect(() => {
    choicesRef.current = choices
    setChoicesRef.current = setChoices
    watchedRef.current = watching
  })

  const load = (first: boolean) =>
    call.run(async () => {
      const r = await client.getAssistants()
      setList(r.assistants)
      if (first && choices.assistants.length === 0) setChoices({ ...choices, assistants: defaultChoice(r.assistants) })
    })

  useEffect(() => {
    void load(true)
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // The look-again loop: only while something is watched and the tab is visible; one call at a time;
  // an error is ignored (the next round tries again; "Check again" shows errors).
  const polling = useRef(false)
  const poll = useCallback(async () => {
    if (polling.current || document.visibilityState !== 'visible') return
    polling.current = true
    try {
      const r = await client.getAssistants()
      setList(r.assistants)
      const arrived = r.assistants.filter((a) => a.found === 'app').map((a) => a.id)
      setWatching((w) => (w.some((id) => arrived.includes(id)) ? w.filter((id) => !arrived.includes(id)) : w))
      // An app the person just got is meant to be used: pick it, unless it already has a connection of someone else's.
      const c = choicesRef.current
      const fresh = r.assistants.filter((a) => a.found === 'app' && selectable(a) && a.entry !== 'foreign' && !c.assistants.includes(a.id) && watchedRef.current.includes(a.id))
      if (fresh.length > 0) setChoicesRef.current({ ...c, assistants: [...c.assistants, ...fresh.map((a) => a.id)] })
    } catch {
      /* try again next round */
    } finally {
      polling.current = false
    }
  }, [client])
  useEffect(() => {
    if (watching.length === 0) return
    let stopped = false
    let timer: ReturnType<typeof setTimeout> | undefined
    const began = Date.now()
    const loop = async () => {
      if (Date.now() - began >= MAX_WATCH_MS) {
        setWatching([])
        return
      }
      await poll()
      if (!stopped) timer = setTimeout(() => void loop(), POLL_MS)
    }
    timer = setTimeout(() => void loop(), POLL_MS)
    return () => {
      stopped = true
      if (timer) clearTimeout(timer)
    }
  }, [watching.length, poll])

  const onGet = (id: AssistantId) => setWatching((w) => (w.includes(id) ? w : [...w, id]))

  const usable = list?.filter(selectable) ?? []
  const picked = choices.assistants.filter((id) => usable.some((a) => a.id === id))
  const unresolved = picked.some((id) => usable.find((a) => a.id === id)?.entry === 'foreign' && !choices.replaceForeign.includes(id))
  const canNext = picked.length > 0 && !unresolved

  return (
    <StepFrame
      lead={<p>{t('ui.assistants.lead')}</p>}
      canNext={canNext}
      hintKey={unresolved ? 'ui.assistants.hint_foreign' : 'ui.assistants.hint_next'}
    >
      <div role="status" className="status-line">
        {call.busy && (
          <>
            <Spinner />
            {t('ui.assistants.looking')}
          </>
        )}
      </div>
      {reloaded && <p className="notice notice-info">{t('ui.assistants.reloaded')}</p>}
      <ErrorNotice error={call.error} onRetry={() => void load(false)} readOnly />
      {list && (
        <fieldset className="plain-fieldset">
          <legend className="sr-only">{t('ui.assistants.legend')}</legend>
          <ul className="choice-list">
            {list.map((a) => (
              <Card key={a.id} a={a} choices={choices} setChoices={setChoices} watching={watching.includes(a.id)} onGet={onGet} />
            ))}
          </ul>
        </fieldset>
      )}
      {list && usable.length === 0 && <p className="notice notice-info">{t('ui.assistants.none_installed')}</p>}
      {list && (
        <div className="actions">
          <button type="button" className="btn small" onClick={() => void load(false)} disabled={call.busy}>
            <Refresh />
            {t('ui.common.check_again')}
          </button>
        </div>
      )}
    </StepFrame>
  )
}
