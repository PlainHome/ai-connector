// The values the "what this program sends and stores" page builds text keys
// from. keys.test.ts checks that every key they make exists in the catalogue.
/** The ids that make the keys ui.promise.kept.<id>.* and ui.promise.asks.<id>.*; the catalogue test checks them. */
export const KEPT_PARTS = ['name', 'what', 'goes'] as const
export const SECRET_KINDS = ['no', 'maybe', 'ha_access', 'run_key', 'ssh_key', 'ha_config', 'ha_backup'] as const

/** Window text by system. A system the page does not know is treated as Linux (the browser). */
export function windowKey(system: string): 'windows' | 'darwin' | 'linux' {
  return system === 'windows' || system === 'darwin' ? system : 'linux'
}

/** The focusable things inside a node, in tab order, for the dialog's focus trap. */
export function focusables(root: HTMLElement): HTMLElement[] {
  const sel = 'a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), summary, [tabindex]:not([tabindex="-1"])'
  return Array.from(root.querySelectorAll<HTMLElement>(sel)).filter((el) => !el.closest('[hidden]') && !inClosedFold(el))
}

/** Inside a <details> that is shut, only its <summary> can take the focus. */
function inClosedFold(el: HTMLElement): boolean {
  for (let d = el.closest('details'); d; d = d.parentElement?.closest('details') ?? null) {
    if (!d.open && !el.closest('summary')?.parentElement?.isSameNode(d)) return true
  }
  return false
}
