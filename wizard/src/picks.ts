// Whether assistants were picked in this browser session. The picks themselves live only in the page's
// memory, so a reload loses them; this flag survives a reload (and not a restart of the program: a new
// run has a new page) and lets the assistants page say "your picks are gone" only when that is true.
// Storage can be missing or blocked: every access is guarded, and without it the page says nothing.
const KEY = 'plainhome-ai-connector.assistants.picked'

function store(): Storage | null {
  try {
    return window.sessionStorage ?? null
  } catch {
    return null
  }
}

export function markPicked(): void {
  try {
    store()?.setItem(KEY, '1')
  } catch {
    /* nothing to remember */
  }
}

export function pickedBefore(): boolean {
  try {
    return store()?.getItem(KEY) === '1'
  } catch {
    return false
  }
}

export const PICKS_KEY = KEY
