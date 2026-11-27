// "Details" of a row of changes: the full places on this computer that the
// sentence names only by their short names.
import { useI18n } from '../i18n.ts'

interface Props {
  places: { key: string; value: string }[]
}

export default function RowDetails({ places }: Props) {
  const { t, has } = useI18n()
  if (places.length === 0) return null
  return (
    <details className="row-details">
      <summary>{t('ui.common.details')}</summary>
      <dl>
        {places.map((p) => (
          <div key={p.key}>
            <dt>{has(`ui.row.place.${p.key}`) ? t(`ui.row.place.${p.key}`) : t('ui.row.place.file')}</dt>
            <dd>
              <code>{p.value}</code>
            </dd>
          </div>
        ))}
      </dl>
    </details>
  )
}
