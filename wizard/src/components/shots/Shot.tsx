// A picture of a real screen, with its credit. The one place an <img> may appear
// (catalog/promise_scan_test.go): the file comes from catalog/installways.json,
// is served by the program itself, and every text comes from the catalogue.
import installWaysData from '../../../../catalog/installways.json'
import { useI18n } from '../../i18n.ts'

export type ShotId =
  | 'win_smartscreen'
  | 'win_setup'
  | 'hai_choose'
  | 'hai_admin'
  | 'hai_stick'
  | 'hai_done'
  | 'live_disks'
  | 'live_done'

interface ShotData {
  id: string
  file: string
  credit: 'hai' | 'windows' | 'none'
  width: number
  height: number
}

const SHOTS = (installWaysData as unknown as { shots: ShotData[] }).shots

// Written out in full, so that each catalogue key can be found in the code.
const ALT: Record<ShotId, string> = {
  win_smartscreen: 'ui.install.shot.win_smartscreen.alt',
  win_setup: 'ui.install.shot.win_setup.alt',
  hai_choose: 'ui.install.shot.hai_choose.alt',
  hai_admin: 'ui.install.shot.hai_admin.alt',
  hai_stick: 'ui.install.shot.hai_stick.alt',
  hai_done: 'ui.install.shot.hai_done.alt',
  live_disks: 'ui.install.shot.live_disks.alt',
  live_done: 'ui.install.shot.live_done.alt',
}

export function Shot({ id }: { id: ShotId }) {
  const { t } = useI18n()
  const shot = SHOTS.find((s) => s.id === id)
  if (!shot) return <></>
  return (
    <figure className="shot">
      <img src={`/shots/${shot.file}`} alt={t(ALT[id])} width={shot.width} height={shot.height} />
      <figcaption className="shot-credit">
        {/* Windows' own window: the page itself says that its words follow the language of the person's Windows. */}
        {shot.credit === 'windows' ? (
          <span>{t('ui.install.shot.credit.windows')}</span>
        ) : (
          <>
            <span>{t('ui.install.shot.english_only')}</span>{' '}
            {shot.credit === 'hai' ? <span>{t('ui.install.shot.credit.hai')}</span> : null}
          </>
        )}
      </figcaption>
    </figure>
  )
}
