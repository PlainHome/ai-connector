// The change mark: every change to the user's system wears it, from the Welcome
// list to the plan and the journal, so the user learns one sign.
export function ChangeMark({ state = 'planned' }: { state?: 'planned' | 'ok' | 'failed' | 'running' | 'undone' }) {
  return <span className={`change-mark change-mark-${state}`} aria-hidden="true" />
}
