// Moving through a way's pages on one system.
import type { InstallPage } from '../../api/types.ts'

/** The systems the pages know. Any other answer (or none) is an unknown system. */
export const KNOWN_SYSTEMS: readonly string[] = ['windows', 'darwin', 'linux']
export const isKnownSystem = (system: string) => KNOWN_SYSTEMS.includes(system)

/**
 * The page is shown on this system (a page with no systems list is shown on every system). On an unknown
 * system every page is shown: a page a person may meet is better explained than skipped.
 */
export const shownOn = (p: InstallPage, system: string) => !p.systems || !isKnownSystem(system) || p.systems.includes(system)

/** The index of the next (dir 1) or previous (dir -1) page this system shows, or -1. */
export function stepFrom(pages: InstallPage[], i: number, dir: 1 | -1, system: string): number {
  for (let j = i + dir; j >= 0 && j < pages.length; j += dir) if (shownOn(pages[j], system)) return j
  return -1
}
