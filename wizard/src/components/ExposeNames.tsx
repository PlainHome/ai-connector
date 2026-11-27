// The friendly names behind an expose row ("23 devices"), folded away but one
// keypress from view, so the user can read every name before applying.
import { useI18n } from '../i18n.ts'

export default function ExposeNames({ params }: { params?: Record<string, string> }) {
  const { t } = useI18n()
  const names = (params?.names ?? '').split('\n').map((n) => n.trim()).filter(Boolean)
  if (names.length === 0) return null
  return (
    <details className="names">
      <summary>{t('ui.plan.show_names', { count: params?.count ?? String(names.length) })}</summary>
      <ul>
        {names.map((n, i) => (
          <li key={`${n}-${i}`}>{n}</li>
        ))}
      </ul>
    </details>
  )
}
