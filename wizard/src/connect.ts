// Reading the result of an apply. The engine stops at the first failure and
// reports the rest as not attempted (engine.not_attempted).
import type { AppliedChange, AssistantId } from './api/types.ts'

export const NOT_ATTEMPTED = 'engine.not_attempted'
export const PLAN_CHANGED = 'engine.plan_changed'

export type RowState = 'planned' | 'running' | 'ok' | 'failed' | 'skipped'

export function rowState(r: AppliedChange | undefined, running: boolean): RowState {
  if (!r) return running ? 'running' : 'planned'
  if (r.ok) return 'ok'
  return r.error === NOT_ATTEMPTED ? 'skipped' : 'failed'
}

export function summary(changes: AppliedChange[]) {
  const made = changes.filter((c) => c.ok).length
  const skipped = changes.filter((c) => !c.ok && c.error === NOT_ATTEMPTED).length
  return { made, skipped, failed: changes.length - made - skipped, total: changes.length }
}

/** Whether every change that belongs to this assistant was made. */
export function assistantChangesOk(changes: AppliedChange[], id: AssistantId): boolean {
  return changes.filter((c) => c.params?.assistant_id === id).every((c) => c.ok)
}
