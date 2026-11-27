// Choose the access level. Both levels are described honestly, both halves of each.
// Full helper needs a Supervisor (Home Assistant OS) and one explicit tick.
import { useEffect, useState } from 'react'
import type { JournalEntry } from '../api/types.ts'
import Fold from '../components/Fold.tsx'
import StepFrame from '../components/StepFrame.tsx'
import { effectiveAccess, fullAvailable as hasFull, useApi, useWizard } from '../context.ts'
import { useI18n } from '../i18n.ts'
import { isFullLive } from '../journal.ts'

// Full helper has one more line that stays in view: where its keys are, and what that means.
const SHORT = { control: ['can', 'risk', 'stop'], full: ['can', 'risk', 'keys', 'stop'] } as const

const ROWS = [
  ['can_heading', 'can', ''],
  ['limit_heading', 'scope', ''],
  ['token_heading', 'token', 'is-key'],
  ['wrong_heading', 'wrong', ''],
  ['stop_heading', 'stop', ''],
] as const

export default function Access() {
  const { t } = useI18n()
  const { choices, setChoices, state, resync, catalog } = useWizard()
  const client = useApi()
  // Full helper from an earlier run: choosing Control does not take it away, and the page says so.
  const [entries, setEntries] = useState<JournalEntry[] | null>(null)
  useEffect(() => {
    let live = true
    Promise.resolve(client.getJournal()).then(
      (j) => live && setEntries(j.entries),
      () => live && setEntries(null),
    )
    return () => {
      live = false
    }
  }, [client, resync])
  const fullInPlace = isFullLive(entries, state.base_url)
  // No facts (before Check ran) counts like no Supervisor, and a Full choice then counts as nothing.
  const fullAvailable = hasFull(state)
  const eff = effectiveAccess(choices, state)
  const control = eff.access === 'control'
  const full = eff.access === 'full'
  const canNext = control || (full && eff.confirmFull)
  const hintKey = full ? 'ui.access.hint_confirm' : 'ui.access.hint_next'

  // Three short lines per level; everything the long texts say stays behind "Details".
  const short = (level: 'control' | 'full') => (
    <ul className="level-short">
      {SHORT[level].map((row) => (
        <li key={row} id={level === 'full' && (row === 'risk' || row === 'keys') ? `level-full-${row}` : undefined}>
          <strong>{t(`ui.access.short.${row}`)}</strong> {t(`ui.access.${level}.short_${row}`)}
        </li>
      ))}
    </ul>
  )

  const details = (level: 'control' | 'full') => (
    <Fold title={t('ui.common.details')} className="level-details">
      <dl className="level-facts">
        {ROWS.map(([head, row, cls]) => (
          <div key={row} className={cls || undefined}>
            <dt>{t(`ui.access.${head}`)}</dt>
            <dd>{t(`ui.access.${level}.${row}`)}</dd>
          </div>
        ))}
      </dl>
      <div className="level-examples">
        <p>{t('ui.access.examples_heading')}</p>
        <ul>
          {[1, 2, 3].map((n) => (
            <li key={n}>{t(`ui.done.${level}.${n}`)}</li>
          ))}
        </ul>
      </div>
      {level === 'control' && fullAvailable && <p className="field-hint">{t('ui.access.control.move_up')}</p>}
    </Fold>
  )

  return (
    <StepFrame lead={<p>{t('ui.access.lead')}</p>} canNext={canNext} hintKey={hintKey}>
      {fullInPlace && (
        <p className="notice-title" id="full-in-place">
          {t('ui.access.full_in_place', { step: t(catalog.steps.find((x) => x.id === 'access')?.title ?? 'step.access.title') })}
        </p>
      )}
      <fieldset className="plain-fieldset levels">
        <legend className="sr-only">{t('ui.access.legend')}</legend>
        <div className={`level${control ? ' is-picked' : ''}`}>
          <div className="level-head">
            <input type="radio" id="level-control" name="level" checked={control} onChange={() => setChoices({ ...choices, access: 'control', confirmFull: false })} />
            <label htmlFor="level-control" className="level-title">
              {t('ui.access.control.title')}
            </label>
            <span className="tag tag-ok">{t('ui.access.suggested')}</span>
          </div>
          <p className="level-summary">{t('ui.access.control.summary')}</p>
          {short('control')}
          {details('control')}
        </div>

        <div className={`level${full ? ' is-picked' : ''}${fullAvailable ? '' : ' is-unavailable'}`}>
          <div className="level-head">
            <input
              type="radio"
              id="level-full"
              name="level"
              checked={full}
              disabled={!fullAvailable}
              aria-describedby={fullAvailable ? undefined : 'level-full-why'}
              onChange={() => setChoices({ ...choices, access: 'full', confirmFull: false })}
            />
            <label htmlFor="level-full" className="level-title">
              {t('ui.access.full.title')}
            </label>
          </div>
          <p className="level-summary">{t('ui.access.full.summary')}</p>
          {short('full')}
          {details('full')}
          {!fullAvailable && (
            <p className="field-hint" id="level-full-why">
              {t('ui.access.full.needs_os')}
            </p>
          )}
          {full && (
            <div className="level-confirm">
              <input type="checkbox" id="confirm-full" checked={eff.confirmFull} aria-describedby="level-full-risk level-full-keys" onChange={(e) => setChoices({ ...choices, confirmFull: e.target.checked })} />
              <label htmlFor="confirm-full">{t('ui.access.full.confirm')}</label>
            </div>
          )}
        </div>
      </fieldset>
      {fullAvailable && <p className="field-hint">{t('ui.access.control.not_sure')}</p>}
    </StepFrame>
  )
}
