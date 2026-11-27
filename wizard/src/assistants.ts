// Which assistants can be picked, and which are picked when nothing was chosen yet.
import type { Assistant, AssistantId } from './api/types.ts'

export const selectable = (a: Assistant): boolean => a.installed && a.supported

/** Nothing is ticked by itself, except an assistant this program connected before. */
export function defaultChoice(list: Assistant[]): AssistantId[] {
  return list.filter((a) => selectable(a) && a.entry === 'ours').map((a) => a.id)
}

/** The three lines of the cost line, by what the maker's pages settle. */
export const costKey = (a: Assistant): string => `ui.assistants.cost.${a.plan.need === 'free' ? 'free' : a.plan.need === 'paid' ? 'paid' : 'unknown'}`
