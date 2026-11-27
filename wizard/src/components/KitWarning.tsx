// The warning that a backup is locked with a key: shown on the safety backup
// step and on the last page. A bordered block with an icon and a heading, the
// way to download the emergency kit, and the same proof as the Automatic backups
// step. Once the key is proven, only the confirmation is shown, everywhere.
import { useI18n } from '../i18n.ts'
import { Alert } from './Icons.tsx'
import KitProofControls from './KitProofControls.tsx'
import LinkOut from './LinkOut.tsx'

interface Props {
  proven: boolean
  onProven: () => void
}

export default function KitWarning({ proven, onProven }: Props) {
  const { t } = useI18n()
  if (proven) {
    return (
      <div className="block kit-proven">
        <KitProofControls proven onProven={onProven} />
      </div>
    )
  }
  return (
    <section className="block kit kit-alert" aria-labelledby="b-kitwarn">
      <h2 id="b-kitwarn">
        <Alert />
        {t('ui.kitwarn.heading')}
      </h2>
      <p className="kit-first">{t('ui.kitwarn.body')}</p>
      <LinkOut link="backup_overview" titleKey="ui.backups.kit_link" descKey="ui.backups.kit_link_desc" />
      <p>{t('ui.backups.kit_step2')}</p>
      <KitProofControls proven={false} onProven={onProven} />
    </section>
  )
}
