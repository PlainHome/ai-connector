// The state of the try-it cards on the Done page, kept by the page itself: the page decides its one main
// button in the same render (the card's "It worked", or Finish), so there is never a moment with two.
import { useMemo, useState, type Dispatch, type SetStateAction } from 'react'
import type { AssistantId, JournalEntry } from '../api/types.ts'

export type Status = 'pending' | 'worked' | 'later'

export interface TryState {
  status: Record<string, Status>
  setStatus: Dispatch<SetStateAction<Record<string, Status>>>
  current: string | null
  setCurrent: (id: string | null) => void
  statusOf: (id: string) => Status
  /** The card shown: the one the person is on, else the first assistant not tried yet. */
  shown: string | null
  /** A card with its "It worked" button is on the page (it is then the page's main button). */
  cardShown: boolean
}

/** The state of the try-it cards for ids, kept by the page that shows them. */
export function useTryCards(ids: AssistantId[], entries: JournalEntry[]): TryState {
  const triedBefore = useMemo(() => {
    const m = new Map<string, string>()
    for (const e of entries) if (e.kind === 'tried' && !e.undone) m.set(e.params.assistant_id ?? e.target, e.time)
    return m
  }, [entries])
  const [status, setStatus] = useState<Record<string, Status>>({})
  const [current, setCurrent] = useState<string | null>(null)
  const statusOf = (id: string): Status => status[id] ?? (triedBefore.has(id) ? 'worked' : 'pending')
  const shown = current && ids.includes(current as AssistantId) ? current : (ids.find((id) => statusOf(id) === 'pending') ?? null)
  const cardShown = ids.length > 0 && !!shown && statusOf(shown) !== 'worked'
  return { status, setStatus, current, setCurrent, statusOf, shown, cardShown }
}
