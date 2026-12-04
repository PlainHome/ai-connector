// Done: what changed, ideas to try (the list follows the access level: a kept working
// live Full access means Full helper), undo and revoke, and finishing,
// which revokes the program's own sign-in and stops it.
import { useEffect, useLayoutEffect, useMemo, useState } from 'react'
import { ASSISTANT_IDS, type BackupsView, type JournalEntry, type UndoResult } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import { ApiError } from '../api/client.ts'
import { Power, Spinner } from '../components/Icons.tsx'
import FolderLeft from '../components/FolderLeft.tsx'
import Fold from '../components/Fold.tsx'
import KitWarning from '../components/KitWarning.tsx'
import JournalList from '../components/JournalList.tsx'
import { forThisHome, isFullLive, newestLive, otherHomeResults, undoableEntries } from '../journal.ts'
import LinkOut from '../components/LinkOut.tsx'
import StepFrame from '../components/StepFrame.tsx'
import TryCards from '../components/TryCards.tsx'
import { useTryCards } from '../components/tryState.ts'
import UndoPanel from '../components/UndoPanel.tsx'
import { useApi, useGuide, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { useCall } from '../useCall.ts'

export default function Done() {
  const { t, lang } = useI18n()
  const client = useApi()
  const { quit, resync, state, go, catalog } = useWizard()
  const guide = useGuide()
  // What the backups are like now (best effort: it needs the sign-in).
  const [backups, setBackups] = useState<BackupsView | null>(null)
  const readBackups = () => Promise.resolve(client.getBackups()).then((v) => setBackups(v ?? null), () => setBackups(null))
  const load = useCall()
  const finish = useCall()
  const nav = useCall()
  const [entries, setEntries] = useState<JournalEntry[] | null>(null)
  const [results, setResults] = useState<Map<string, UndoResult>>(new Map())
  const [deletedFolder, setDeletedFolder] = useState('')

  const read = () =>
    load.run(async () => {
      setEntries((await client.getJournal()).entries)
    })

  useEffect(() => {
    void read()
    void readBackups()
    // Read on open, and again after the event stream reconnected.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [resync])

  // Undo results are shown on the journal entries they belong to, then the journal is re-read.
  const onResults = (r: UndoResult[]) => {
    setResults(new Map(r.map((x) => [x.id, x])))
    void read()
    void readBackups()
  }

  // The server may close before it answers; status 0 then means it stopped.
  const stop = () =>
    finish.run(async () => {
      try {
        await client.quit()
      } catch (e) {
        if (!(e instanceof ApiError && e.status === 0)) throw e
      }
      quit()
    })

  const changes = ([['backups', 'ui.done.change_backups'], ['access', 'ui.done.change_access'], ['assistants', 'ui.done.add_assistant']] as const).filter(([step]) =>
    state.can_visit.includes(step),
  )

  // Every change still in place (the page says "everything is undone" only when none is left)…
  const live = entries ? undoableEntries(entries) : []
  // …and what "Undo everything" takes back: only what was made for the Home Assistant connected now.
  const undoable = live.filter((e) => forThisHome(e, state.base_url))
  // Another Home Assistant's changes are shown as left alone before the click too; a real result wins.
  const shown = new Map([...otherHomeResults(entries, state.base_url).map((r) => [r.id, r] as const), ...results])
  const workdir = newestLive(entries, 'workdir', state.base_url)
  const folder = typeof workdir?.params.folder === 'string' ? workdir.params.folder : ''
  const fullLive = isFullLive(entries, state.base_url)
  // The assistants whose settings this program changed and did not undo: each is told exactly how to restart.
  const connected = ASSISTANT_IDS.filter((id) =>
    entries?.some((e) => e.kind === 'config_file' && !e.undone && e.params.assistant_id === id && forThisHome(e, state.base_url)),
  )
  const homeEntries = useMemo(() => (entries ?? []).filter((e) => forThisHome(e, state.base_url)), [entries, state.base_url])
  // The try-it card's state lives here, so the page knows in the same render whether the card's
  // "It worked" is the main button: Finish is then a plain button, with never a moment of two.
  const tries = useTryCards(connected, homeEntries)
  // A date the engine wrote badly must not take the page down: no date, not a crash.
  const proven = backups?.kit_proven_at ? new Date(backups.kit_proven_at) : null
  const provenDate = proven && !Number.isNaN(proven.getTime()) ? new Intl.DateTimeFormat(lang, { dateStyle: 'long' }).format(proven) : ''
  const allUndone = !!entries && live.length === 0 && entries.some((e) => e.undone)
  // TryCards is shown only then (below); its card's "It worked" is then the main button
  const tryOpen = !allUndone && connected.length > 0 && tries.cardShown
  // The card's "It worked" becomes the main button one render later (before paint), after Finish has
  // become a plain button: inside one render the card is inserted before Finish changes, so turning both
  // at once would leave a moment with two main buttons.
  const [cardMain, setCardMain] = useState(false)
  // a second commit is the point here (state derived during render would land in the same commit)
  // eslint-disable-next-line react-hooks/set-state-in-effect
  useLayoutEffect(() => setCardMain(tryOpen), [tryOpen])

  return (
    <StepFrame
      hideBack={allUndone}
      titleKey={allUndone ? 'ui.done.heading_undone' : 'ui.done.heading'} lead={allUndone ? <p>{t('ui.done.lead_undone', { step: t(catalog.steps.find((x) => x.id === 'access')?.title ?? 'step.access.title') })}</p> : undefined}>
      {/* Locked backups: the warning stands at the top until the key is proven; then a quiet line. */}
      {!allUndone && backups?.encrypted && !backups.kit_proven && (
        <div className="kit-done-warning">
          {backups.kit_waived && <p className="is-emph">{t('ui.done.kit_waived')}</p>}
          <KitWarning proven={false} onProven={() => void readBackups()} />
        </div>
      )}
      {!allUndone && backups?.encrypted && backups.kit_proven && (
        <p className="field-hint kit-done-line">
          {t('ui.done.kit_checked', { date: provenDate })}
        </p>
      )}
      {!allUndone && connected.length > 0 && (
        <ul className="in-place" aria-label={t('ui.done.inplace_label')}>
          <li>{t('ui.done.inplace.assistants', { names: connected.map((id) => t(`ui.assistant.${id}.name`)).join(', ') })}</li>
          <li>{t('ui.done.inplace.level', { level: t(fullLive ? 'ui.try.level.full' : 'ui.try.level.control') })}</li>
          {backups && <li>{t(backups.automatic ? 'ui.done.inplace.backups_on' : 'ui.done.inplace.backups_off')}</li>}
        </ul>
      )}
      {!allUndone && connected.length > 0 && (
        <TryCards ids={connected} level={fullLive ? 'full' : 'control'} folder={folder} entries={homeEntries} onRecorded={() => void read()} tries={tries} main={tryOpen && cardMain} />
      )}
      {!allUndone && connected.length === 0 && (
        <section className="block" aria-labelledby="d-restart">
          <h2 id="d-restart">{t('ui.done.restart_heading')}</h2>
          <p>{t('ui.done.restart_generic')}</p>
          <Fold title={t('ui.done.details_restart')}>
            <p>{t('ui.done.restart_why')}</p>
            <p>{t('ui.done.expect_asks')}</p>
            {fullLive && <p>{t('ui.done.expect_trust')}</p>}
            {fullLive && <p>{folder ? t('ui.done.full_next', { folder }) : t('ui.done.full_next_nofolder')}</p>}
          </Fold>
        </section>
      )}

      {!allUndone && changes.length > 0 && (
        <section className="block" aria-labelledby="d-change">
          <h2 id="d-change">{t('ui.done.change_heading')}</h2>
          <div className="actions start">
            {changes.map(([step, key]) => (
              <button key={step} type="button" className="btn" disabled={nav.busy} onClick={() => void nav.run(() => go(step))}>
                {t(key)}
              </button>
            ))}
          </div>
          <ErrorNotice error={nav.error} readOnly />
        </section>
      )}

      {!allUndone && (
        <section className="block" aria-labelledby="d-guide-ideas">
          <h2 id="d-guide-ideas">{t('ui.guide.heading')}</h2>
          <div className="actions start">
            <button type="button" className="btn" onClick={() => guide.open('prompts')}>
              {t('ui.guide.done_button')}
            </button>
            <button type="button" className="btn" onClick={() => guide.open('boards')}>
              {t('ui.guide.done_boards_button')}
            </button>
          </div>
        </section>
      )}

      <section className="block" aria-label={t('ui.done.changed_heading')}>
        <ErrorNotice error={load.error} onRetry={() => void read()} readOnly />
        {/* A change that could not be undone is something to read: the list opens by itself then. */}
        <Fold title={t('ui.done.changed_heading')} forceOpen={Array.from(results.values()).some((r) => !r.ok)}>
          {entries && entries.length === 0 && <p>{t('ui.done.changed_none')}</p>}
          {entries && entries.length > 0 && <JournalList entries={entries} results={shown} />}
          {!allUndone && (
            <>
              <LinkOut link="integrations" titleKey="ui.done.integrations_link" descKey="ui.done.integrations_desc" />
              <LinkOut link="profile_security" titleKey="ui.done.tokens_link" descKey="ui.done.tokens_desc" />
            </>
          )}
        </Fold>
      </section>

      {/* Undo leaves the working folder: say so, and offer to show it or delete it. */}
      {workdir && !fullLive && entries && (
        <FolderLeft
          folder={folder}
          onDeleted={(f) => {
            setDeletedFolder(f)
            void read()
          }}
        />
      )}
      {deletedFolder && !workdir && (
        <p className="notice-title" role="status">
          {t('ui.done.folder_deleted', { folder: deletedFolder })}
        </p>
      )}

      {entries && <UndoPanel undoable={undoable} onResults={onResults} shortKey="ui.done.undo_short" staysKey={workdir ? 'ui.done.undo_stays' : undefined} />}

      <section className="block finish" aria-labelledby="d-finish">
        <h2 id="d-finish">{t('ui.done.finish_heading')}</h2>
        <p>{t(allUndone ? 'ui.done.finish_body_undone' : 'ui.done.finish_body')}</p>
        <Fold title={t('ui.done.finish_details')}>
          <p>{t('ui.common.stops_note')}</p>
        </Fold>
        <div className="actions start">
          <button type="button" className={tryOpen ? 'btn' : 'btn primary'} onClick={() => void stop()} disabled={finish.busy}>
            {finish.busy ? <Spinner /> : <Power />}
            {t('ui.done.finish')}
          </button>
        </div>
        <ErrorNotice error={finish.error} onRetry={() => void stop()} />
      </section>
    </StepFrame>
  )
}
