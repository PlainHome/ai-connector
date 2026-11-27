// The emergency kit is proven, not ticked. The most visible block on the
// Automatic backups page: a bordered warning that says first that a backup you
// cannot open is not a backup, then three numbered steps; the last one is the
// proof, by choosing the kit file (read on this computer, compared by the
// program, never uploaded) or by typing the last four characters of the key.
// The program answers only yes or no and Continue stays locked until yes.
import { useId } from 'react'
import { useI18n } from '../i18n.ts'
import { Alert } from './Icons.tsx'
import KitProofControls from './KitProofControls.tsx'
import LinkOut from './LinkOut.tsx'

interface Props {
  proven: boolean
  onProven: () => void
  /** The way out: a deliberate tick that goes on without the proof. */
  waive: boolean
  onWaive: (v: boolean) => void
}

export default function KitProof({ proven, onProven, waive, onWaive }: Props) {
  const { t } = useI18n()
  const waiveId = useId()
  return (
    <section className="block kit kit-alert" aria-labelledby="b-kit">
      <h2 id="b-kit">
        <Alert />
        {t('ui.backups.kit_heading')}
      </h2>
      <p className="kit-first">{t('ui.backups.kit_warning')}</p>
      <p>{t('ui.backups.kit_why')}</p>
      <ol className="kit-steps">
        <li>
          <p>{t('ui.backups.kit_step1')}</p>
          <LinkOut link="backup_overview" titleKey="ui.backups.kit_link" descKey="ui.backups.kit_link_desc" />
        </li>
        <li>
          <p>{t('ui.backups.kit_step2')}</p>
          <KitProofControls proven={proven} onProven={onProven} />
          {!proven && (
            <label className={`confirm${waive ? ' is-confirmed' : ''}`} htmlFor={waiveId}>
              <input id={waiveId} type="checkbox" checked={waive} onChange={(e) => onWaive(e.target.checked)} />
              <span>{t('ui.backups.kit_waive')}</span>
            </label>
          )}
        </li>
        <li>
          <p>{t('ui.backups.kit_step3')}</p>
        </li>
      </ol>
    </section>
  )
}
