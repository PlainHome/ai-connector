// "First prompts": ideas to give an assistant, in groups, each a sentence to copy; what each
// will probably need from the person; which ones need Full helper. It stands in place of the
// current step. It can be opened from the rail and from the last page.
import { useEffect, useRef, useState } from 'react'
import { IDEA_GROUPS } from '../api/types.ts'
import type { JournalEntry } from '../api/types.ts'
import ErrorNotice from '../components/ErrorNotice.tsx'
import Fold from '../components/Fold.tsx'
import IdeaCard, { type FullWay } from '../components/IdeaCard.tsx'
import { fullAvailable, useApi, useGuide, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { forThisHome, isFullLive } from '../journal.ts'
import { useCall } from '../useCall.ts'

export default function Prompts() {
  const { t, tn } = useI18n()
  const client = useApi()
  const { state, catalog, go, resync } = useWizard()
  const guide = useGuide()
  const nav = useCall()
  const h1 = useRef<HTMLHeadingElement>(null)
  const [lastCopied, setLastCopied] = useState<string | null>(null)
  const scrollTimer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const [entries, setEntries] = useState<JournalEntry[] | null>(null)
  const groups = IDEA_GROUPS.filter((g) => catalog.ideas.some((i) => i.group === g))
  // The first group starts open; a chip opens its group and takes the person there.
  const [openGroups, setOpenGroups] = useState<string[]>(groups.slice(0, 1))

  useEffect(() => {
    h1.current?.focus()
    return () => clearTimeout(scrollTimer.current)
  }, [])
  useEffect(() => {
    let live = true
    Promise.resolve(client.getJournal()).then(
      (j) => live && setEntries(j.entries),
      () => live && setEntries([]),
    )
    return () => {
      live = false
    }
  }, [client, resync])

  const fullLive = isFullLive(entries, state.base_url)
  // The move-up button shows only when the engine would open the access step right now (or it is the
  // current step). Otherwise one sentence says what comes first; and when the program knows that this
  // Home Assistant cannot offer Full helper, it says so.
  const reachable = state.can_visit.includes('access') || state.current === 'access'
  const way: FullWay = state.facts && !fullAvailable(state) ? 'never' : reachable && fullAvailable(state) ? 'access' : 'wait'
  const connected = !!entries?.some((e) => e.kind === 'config_file' && !e.undone && forThisHome(e, state.base_url))

  const moveUp = () =>
    nav.run(async () => {
      if (state.current !== 'access') await go('access')
      guide.close()
    })
  const show = (g: string) => {
    setOpenGroups((o) => (o.includes(g) ? o : [...o, g]))
    clearTimeout(scrollTimer.current)
    scrollTimer.current = setTimeout(() => document.getElementById(`grp-${g}`)?.scrollIntoView?.({ block: 'start' }), 0)
  }
  const total = catalog.ideas.length

  return (
    <section className="step guide" aria-labelledby="step-title">
      <header className="step-head">
        <h1 id="step-title" ref={h1} tabIndex={-1}>
          {t('ui.guide.prompts_title')}
        </h1>
        <div className="lead">
          <p>{t('ui.guide.prompts_lead')}</p>
        </div>
        {/* A safety sentence: in normal text, right under the introduction, not at the foot. */}
        <p>{t('ui.guide.how')}</p>
      </header>
      <div className="step-body">
        <nav className="chips" aria-label={t('ui.guide.groups_label')}>
          {groups.map((g) => (
            <button key={g} type="button" className="chip chip-group" onClick={() => show(g)}>
              {t(`ui.guide.group.${g}`)} <b>{catalog.ideas.filter((i) => i.group === g).length}</b>
            </button>
          ))}
        </nav>
        {groups.map((g) => {
          const ideas = catalog.ideas.filter((i) => i.group === g)
          return (
            <div key={g} id={`grp-${g}`} className="idea-group">
              <Fold
                title={t(`ui.guide.group.${g}`)}
                status={tn('ui.guide.group_count', ideas.length, { n: ideas.length })}
                open={openGroups.includes(g)}
                onOpenChange={(o) => setOpenGroups((cur) => (o ? [...cur, g] : cur.filter((x) => x !== g)))}
              >
                <ul className="idea-lines">
                  {ideas.map((idea) => (
                    <IdeaCard key={idea.id} idea={idea} lacksFull={idea.needs_full && !fullLive} way={way} connected={connected} onMoveUp={() => void moveUp()} busy={nav.busy} statusShown={lastCopied === idea.id} onCopyTried={() => setLastCopied(idea.id)} />
                  ))}
                </ul>
              </Fold>
            </div>
          )
        })}
        <p className="field-hint">{t('ui.guide.count_line', { n: total, groups: groups.length })}</p>
      </div>
      <ErrorNotice error={nav.error} readOnly />
      <nav className="step-nav" aria-label={t('ui.common.nav_label')}>
        <button type="button" className="btn ghost" onClick={guide.close}>
          {t('ui.guide.back_steps')}
        </button>
        <span />
      </nav>
    </section>
  )
}
