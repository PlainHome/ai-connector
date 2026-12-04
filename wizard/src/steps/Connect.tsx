// Connect: choose what to share, see the plan, click to apply, watch it happen,
// then see whether each assistant can reach Home Assistant.
import { useEffect, useMemo, useState } from 'react'
import { ApiError } from '../api/client.ts'
import type { AppliedChange, AssistantId, Change, ConnectPlanRequest, ConnectResult, ExposeView, JournalEntry, McpView, UndoResult } from '../api/types.ts'
import ChooseDevices from '../components/ChooseDevices.tsx'
import ErrorNotice from '../components/ErrorNotice.tsx'
import { Check, Info, Spinner } from '../components/Icons.tsx'
import PlanSection, { type Phase } from '../components/PlanSection.tsx'
import StepFrame from '../components/StepFrame.tsx'
import JournalList from '../components/JournalList.tsx'
import UndoPanel from '../components/UndoPanel.tsx'
import VerifyList from '../components/VerifyList.tsx'
import { effectiveAccess, useApi, useWizard } from '../context.ts'
import { PLAN_CHANGED, summary } from '../connect.ts'
import { alreadyShared, initialSelection, riskyToSend, unconfirmed } from '../expose.ts'
import { useI18n } from '../i18n.ts'
import { useReveal } from '../reveal.ts'
import { useCall } from '../useCall.ts'

const CONNECT_KINDS = ['token', 'config_file', 'mcp_entry', 'mcp_scope', 'expose', 'ssh_key', 'ssh_app', 'profile', 'instructions']
// 'ssh_login' is a row of the plan, not a journal kind: its known-hosts file is taken back with the 'ssh_key' entry.

const toggled = (set: Set<string>, ids: string[], on: boolean) => {
  const next = new Set(set)
  for (const id of ids) {
    if (on) next.add(id)
    else next.delete(id)
  }
  return next
}

export default function Connect() {
  const { t } = useI18n()
  const client = useApi()
  const { choices, refresh, go, state, resync } = useWizard()
  const load = useCall()
  const work = useCall()
  const sync = useCall()
  const [mcp, setMcp] = useState<McpView | null>(null)
  const [view, setView] = useState<ExposeView | null>(null)
  const [selected, setSelected] = useState<Set<string>>(new Set())
  const [confirmed, setConfirmed] = useState<Set<string>>(new Set())
  const [phase, setPhase] = useState<Phase>('choose')
  const [plan, setPlan] = useState<Change[]>([])
  const [planId, setPlanId] = useState('')
  const [planChanged, setPlanChanged] = useState(false)
  const [results, setResults] = useState<(AppliedChange | undefined)[]>([])
  const [outcome, setOutcome] = useState<ConnectResult | null>(null)
  const [journal, setJournal] = useState<JournalEntry[]>([])
  // Journal ids of every apply made on this page since it was opened, kept across "try again".
  const [madeIds, setMadeIds] = useState<string[]>([])
  const [undone, setUndone] = useState<Map<string, UndoResult> | null>(null)
  const [chooseAgain, setChooseAgain] = useState(false)
  // Assistants whose own instructions file the person unticked on the plan page (the note defaults to on).
  const [skipNotes, setSkipNotes] = useState<Set<AssistantId>>(new Set())

  // What this program has made so far. Not essential to the page, so a failed read is ignored.
  const readJournal = async () => {
    try {
      setJournal((await client.getJournal()).entries)
    } catch {
      /* the undo offer just stays hidden */
    }
  }
  useEffect(() => {
    let live = true
    client
      .getJournal()
      .then((r) => live && setJournal(r.entries))
      .catch(() => undefined)
    return () => {
      live = false
    }
  }, [client, resync])

  const loadAll = () =>
    load.run(async () => {
      const [m, v] = await Promise.all([client.getMcp(), client.getExpose()])
      setMcp(m)
      setView(v)
      setSelected(initialSelection(v))
    })

  useEffect(() => {
    void loadAll()
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])

  // A repeated index is an update of that row.
  useEffect(
    () =>
      client.events({
        connect: (e) =>
          setResults((prev) => {
            const next = [...prev]
            next[e.index] = e.change
            return next
          }),
      }),
    [client],
  )

  const missingConfirm = view ? unconfirmed(view, selected, confirmed) : []
  // Full that is no longer possible (no Supervisor, or not confirmed) is never sent: the user goes back to Access.
  const eff = effectiveAccess(choices, state)
  const fullBlocked = choices.access === 'full' && (eff.access !== 'full' || !eff.confirmFull)
  const request = useMemo<ConnectPlanRequest>(() => {
    return {
      assistants: choices.assistants,
      // Only what is not shared yet: already shared devices stay as they are.
      expose: [...selected].filter((id) => !view || !alreadyShared(view, id)).sort(),
      confirm_risky: view ? riskyToSend(view, selected, confirmed) : [],
      // never anything since design 5.18 (a connection that is not the program's is never replaced);
      // the field stays on the wire for the engine's request shape
      replace_foreign: [],
      level: eff.access === 'full' ? 'full' : 'control',
      confirm_full: eff.access === 'full' && eff.confirmFull,
      ...(eff.access === 'full' && skipNotes.size > 0 ? { skip_notes: choices.assistants.filter((id) => skipNotes.has(id)) } : {}),
    }
  }, [view, selected, confirmed, choices, eff.access, eff.confirmFull, skipNotes])

  const makePlan = async (changed: boolean, req: ConnectPlanRequest = request) => {
    sync.clear()
    setUndone(null)
    const r = await client.connectPlan(req)
    setPlan(r.changes)
    setPlanId(r.plan_id)
    setResults([])
    setPlanChanged(changed)
    setPhase('planned')
  }
  const review = () => work.run(() => makePlan(false))
  // A note that can be unticked: every row about an assistant's own instructions file that the program would write (or was told to skip).
  const noteRows = plan.filter((c) => c.kind === 'instructions' && c.params?.assistant_id && /\.(add|create|update|declined)\.plan$/.test(c.text))
  const toggleNote = (id: AssistantId, on: boolean) => {
    const next = new Set(skipNotes)
    if (on) next.delete(id)
    else next.add(id)
    setSkipNotes(next)
    void work.run(() => makePlan(false, { ...request, skip_notes: choices.assistants.filter((a) => next.has(a)) }))
  }

  const apply = async () => {
    sync.clear()
    const ok = await work.run(async () => {
      setPhase('applying')
      try {
        const r = await client.connectApply({ ...request, plan_id: planId })
        setResults(r.changes)
        setOutcome(r)
        setMadeIds((prev) => [...new Set([...prev, ...r.changes.flatMap((c) => (c.journal_id ? [c.journal_id] : []))])])
        setPhase('applied')
        await readJournal()
        return true
      } catch (e) {
        // The engine refuses a plan that no longer matches Home Assistant:
        // show the new one and ask for the click again.
        if (e instanceof ApiError && e.error === PLAN_CHANGED) {
          await makePlan(true)
          return false
        }
        setPhase('planned')
        throw e
      }
    })
    // Re-reading the state is a separate step with its own error and retry.
    if (ok) await sync.run(refresh)
  }

  const names = choices.assistants.map((id) => t(`ui.assistant.${id}.name`)).join(', ')
  const sum = outcome ? summary(outcome.changes) : null
  const failed = sum ? sum.failed + sum.skipped : 0
  const outcomeRef = useReveal<HTMLDivElement>(outcome)
  // The panel lists exactly what it undoes, and sends exactly those ids; never "everything".
  const halfDone = phase === 'applied' && failed > 0
  const reopened = phase === 'choose' && state.steps.connect !== 'done'
  // Back from a later step after the changes were made in this run: show what was done, not the picks.
  const alreadyDone = phase === 'choose' && state.steps.connect === 'done' && !chooseAgain
  const sameAddress = (a?: string) => !!a && !!state.base_url && a.replace(/\/+$/, '') === state.base_url.replace(/\/+$/, '')
  const candidates = journal.filter((e) =>
    phase === 'applied' ? madeIds.includes(e.id) : CONNECT_KINDS.includes(e.kind) && sameAddress(e.params?.address),
  )
  const listed = candidates.filter((e) => !e.undone || undone?.has(e.id))
  const ids = listed.filter((e) => !e.undone).map((e) => e.id)
  const showTakeBack = undone !== null || ((halfDone || reopened) && ids.length > 0)
  const kind = phase === 'applied' ? 'takeback' : 'earlier'
  // After an undo the old "changes made" list no longer describes the computer; the undo's own list does.
  const afterUndo = phase === 'applied' && undone !== null
  const takeBack = showTakeBack && (
    <UndoPanel
      undoable={listed.filter((e) => !e.undone)}
      ids={ids}
      headingKey={`ui.connect.${kind}_heading`}
      doesKey="ui.connect.takeback_does"
      buttonKey={`ui.connect.${kind}_button`}
      onResults={(r) => {
        setUndone(new Map(r.map((x) => [x.id, x])))
        void readJournal()
      }}
    >
      <p>{t(`ui.connect.${kind}_body`)}</p>
      <JournalList entries={listed} results={undone ?? new Map()} />
    </UndoPanel>
  )
  const noAssistant = choices.assistants.length === 0
  const lead = phase === 'applied' || alreadyDone ? t('ui.connect.lead_done') : noAssistant ? t('ui.connect.lead_none') : t('ui.connect.lead', { names })

  return (
    <StepFrame
      lead={<p>{lead}</p>}
      canNext={phase === 'applied' || alreadyDone}
      quietNext={phase !== 'applied' && !alreadyDone}
      hintKey={phase !== 'applied' ? 'ui.connect.hint_next' : failed > 0 ? 'ui.connect.hint_failed' : sync.error ? 'ui.connect.hint_refresh' : 'ui.connect.hint_next'}
      hideBack={phase === 'applying'}
      revealKey={phase === 'applied' && failed === 0 && !sync.error ? outcome : null}
    >
      <ErrorNotice error={load.error} onRetry={() => void loadAll()} readOnly />
      {load.busy && (
        <p className="status-line" role="status">
          <Spinner />
          {t('ui.connect.loading')}
        </p>
      )}

      {noAssistant && phase === 'choose' && !alreadyDone && (
        <div className="notice notice-warn">
          <Info className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.connect.no_assistant')}</p>
            <p>{t('ui.connect.no_assistant_why')}</p>
            <button type="button" className="btn small" onClick={() => void go('assistants').catch(() => undefined)}>
              {t('ui.connect.no_assistant_back')}
            </button>
          </div>
        </div>
      )}

      {fullBlocked && phase === 'choose' && !alreadyDone && (
        <div className="notice notice-warn">
          <Info className="notice-icon" />
          <div className="notice-body">
            <p className="notice-title">{t('ui.connect.full_unavailable')}</p>
            <p>{t('ui.connect.full_unavailable_why')}</p>
            <button type="button" className="btn small" onClick={() => void go('access').catch(() => undefined)}>
              {t('ui.connect.full_back')}
            </button>
          </div>
        </div>
      )}

      {alreadyDone && (
        <>
          <div className="notice notice-ok">
            <Check className="notice-icon" />
            <div className="notice-body">
              <p className="notice-title">{t('ui.connect.already_done')}</p>
              <p>{t('ui.connect.already_done_body')}</p>
              <button type="button" className="btn small" onClick={() => setChooseAgain(true)}>
                {t('ui.connect.choose_again')}
              </button>
            </div>
          </div>
          {listed.length > 0 && <JournalList entries={listed} results={new Map()} />}
        </>
      )}

      {phase === 'choose' && !alreadyDone && takeBack}

      {phase === 'choose' && !alreadyDone && view && !fullBlocked && (
        <ChooseDevices
          view={view}
          mcp={mcp}
          selected={selected}
          confirmed={confirmed}
          onToggle={(ids, on) => setSelected(toggled(selected, ids, on))}
          onConfirm={(d, on) => setConfirmed(toggled(confirmed, [d], on))}
          missingConfirm={missingConfirm}
          noAssistant={noAssistant}
          busy={work.busy}
          onReview={() => void review()}
        />
      )}

      {phase === 'planned' && noteRows.length > 0 && (
        <section className="block" aria-labelledby="c-notes">
          <h2 id="c-notes">{t('ui.connect.notes_heading')}</h2>
          <p>{t('ui.connect.notes_intro')}</p>
          <ul className="plain-points">
            {noteRows.map((c) => {
              const id = c.params.assistant_id as AssistantId
              return (
                <li key={id}>
                  <label>
                    <input type="checkbox" checked={!skipNotes.has(id)} disabled={work.busy} onChange={(e) => toggleNote(id, e.target.checked)} />{' '}
                    {t('ui.connect.note_label', { name: t(`ui.assistant.${id}.name`) })}
                  </label>
                </li>
              )
            })}
          </ul>
        </section>
      )}

      {phase !== 'choose' && !afterUndo && (
        <PlanSection
          phase={phase}
          plan={plan}
          results={results}
          outcome={outcome?.changes ?? null}
          planChanged={planChanged}
          busy={work.busy}
          onApply={() => void apply()}
          onChangeChoices={() => {
            setUndone(null) // the results of an undo belong to the list they were shown with
            setPhase('choose')
          }}
        />
      )}
      <ErrorNotice error={work.error} onRetry={() => void review()} />

      {/* Re-reading the state failed: that, not the changes, holds Next back. */}
      {sync.error && (
        <div className="block">
          <div className="notice notice-info">
            <Info className="notice-icon" />
            <div className="notice-body">
              <p className="notice-title">{t('ui.connect.refresh_failed')}</p>
              <button type="button" className="btn small" onClick={() => void sync.run(refresh)} disabled={sync.busy}>
                {sync.busy && <Spinner />}
                {t('ui.connect.refresh_retry')}
              </button>
            </div>
          </div>
          <ErrorNotice error={sync.error} readOnly />
        </div>
      )}

      {phase === 'applied' && outcome && (
        <div ref={outcomeRef}>
          {!afterUndo && <VerifyList verify={outcome.verify} assistants={choices.assistants} changes={outcome.changes} />}
          {phase === 'applied' && takeBack}
          {failed > 0 && (
            <div className="actions">
              <button type="button" className="btn small" onClick={() => void review()} disabled={work.busy}>
                {t('ui.connect.try_again')}
              </button>
            </div>
          )}
        </div>
      )}
    </StepFrame>
  )
}
