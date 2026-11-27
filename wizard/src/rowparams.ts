// A sentence about a change names files and folders by their own short names;
// the full places are behind the row's "Details". Rows are rendered from a text
// key and its parameters, so entries written by earlier builds (with a full
// path inside the sentence's parameter) render the same way.
import type { Params } from './i18n.ts'

/** Parameters that hold a place on this computer. */
export const PATH_KEYS = ['file', 'public_file', 'known_hosts_file', 'ssh_config_file', 'backup_file', 'previous_file', 'side', 'path', 'folder', 'undo_copy'] as const

/** The last part of a path, whichever way its separators lean. */
export function shortName(p: string): string {
  const parts = p.split(/[\\/]+/).filter((x) => x !== '')
  return parts.length > 0 ? parts[parts.length - 1] : p
}

export interface PlainRow {
  /** The parameters with every place shortened to its own name. */
  params: Params
  /** The places that were shortened, in full. */
  places: { key: string; value: string }[]
}

export function plainParams(params: Record<string, string | number> | undefined): PlainRow {
  const out: Params = {}
  const places: { key: string; value: string }[] = []
  for (const [k, v] of Object.entries(params ?? {})) {
    if ((PATH_KEYS as readonly string[]).includes(k) && typeof v === 'string' && v !== '') {
      const short = shortName(v)
      out[k] = short
      if (short !== v) places.push({ key: k, value: v })
    } else {
      out[k] = v
    }
  }
  return { params: out, places }
}
