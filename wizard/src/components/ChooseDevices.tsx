// Connect, first part: what the MCP server will be, which devices to share,
// and the button that asks the engine for the list of changes.
import type { ExposeView, McpView } from '../api/types.ts'
import { useI18n } from '../i18n.ts'
import ExposeList from './ExposeList.tsx'
import Fold from './Fold.tsx'
import { Info, Spinner } from './Icons.tsx'
import LinkOut from './LinkOut.tsx'

interface Props {
  view: ExposeView
  mcp: McpView | null
  selected: Set<string>
  confirmed: Set<string>
  onToggle: (ids: string[], on: boolean) => void
  onConfirm: (key: string, on: boolean) => void
  missingConfirm: string[]
  noAssistant: boolean
  busy: boolean
  onReview: () => void
}

export default function ChooseDevices(p: Props) {
  const { t } = useI18n()
  const blocked = p.missingConfirm.length > 0 || p.noAssistant
  return (
    <>
      {p.mcp && (
        <p className="aside-note">
          <Info />
          {t(p.mcp.entry === 'absent' ? 'ui.connect.mcp_absent_short' : p.mcp.scope === 'broad' ? 'ui.connect.mcp_broad' : 'ui.connect.mcp_present_short')}
        </p>
      )}
      <section className="block" aria-labelledby="c-share">
        <h2 id="c-share">{t('ui.connect.share_heading')}</h2>
        <p>{t('ui.connect.share_short')}</p>
        {p.view.ungrouped && (
          <p className="aside-note" role="status">
            <Info />
            {t('ui.expose.ungrouped')}
          </p>
        )}
        <p className="aside-note">
          <Info />
          {t('ui.connect.voice_note')}
        </p>
        <Fold title={t('ui.common.details')}>
          {p.mcp && p.mcp.scope !== 'broad' && <p>{t(p.mcp.entry === 'absent' ? 'ui.connect.mcp_absent' : 'ui.connect.mcp_present')}</p>}
          <p>{t('ui.connect.share_intro')}</p>
          <p>{t('ui.expose.all_note')}</p>
          <p>{t('ui.connect.other_kinds')}</p>
          <p>{t('ui.connect.expose_desc')}</p>
        </Fold>
        <ExposeList view={p.view} selected={p.selected} confirmed={p.confirmed} onToggle={p.onToggle} onConfirm={p.onConfirm} />
        <LinkOut link="expose" titleKey="ui.connect.expose_link" />
      </section>
      <div className="actions">
        {blocked && (
          <p className="nav-hint" id="review-hint">
            {t(p.noAssistant ? 'ui.connect.no_assistant' : 'ui.connect.hint_confirm')}
          </p>
        )}
        <button
          type="button"
          className="btn primary"
          onClick={p.onReview}
          disabled={p.busy || blocked}
          aria-describedby={blocked ? 'review-hint' : undefined}
        >
          {p.busy && <Spinner />}
          {t('ui.connect.review')}
        </button>
      </div>
    </>
  )
}
