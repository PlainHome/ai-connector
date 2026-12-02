// The one value the install pages keep in the browser: how long the search has run, so that a reload of
// the watch page does not start the count again. The way and page are kept by the engine (state.json).
// sessionStorage may be missing or throw (private windows, some embedded browsers): every access is
// guarded, and the page works as before without it.
export const KEY_ELAPSED = 'plainhome-ai-connector.install.elapsed'

function store(): Storage | null {
  try {
    return window.sessionStorage ?? null
  } catch {
    return null
  }
}
export function saveNum(key: string, n: number) {
  try {
    store()?.setItem(key, String(Math.floor(n)))
  } catch {
    /* no storage: nothing is kept */
  }
}
export function loadNum(key: string): number | null {
  try {
    const v = store()?.getItem(key)
    return v != null && /^\d{1,12}$/.test(v) ? Number(v) : null
  } catch {
    return null
  }
}
export function clearStored() {
  try {
    store()?.removeItem(KEY_ELAPSED)
  } catch {
    /* ignore */
  }
}
