// Journal rules shared by the Done page and the undo panel.
import type { JournalEntry, UndoResult } from './api/types.ts'

/** The safety backup, its copy on this computer, the working folder and the notes that the person tried an assistant are journalled but never undone. */
export const isKept = (e: JournalEntry): boolean => e.kind === 'safety_backup' || e.kind === 'backup_copy' || e.kind === 'kit_proof' || e.kind === 'workdir' || e.kind === 'tried' || e.kind === 'helpers' || e.kind === 'workdir_deleted'

export const undoableEntries = (entries: JournalEntry[]): JournalEntry[] => entries.filter((e) => !e.undone && !isKept(e))

/** Left alone on purpose, not a failure: changed since, or made on another Home Assistant. */
const LEFT_ALONE = ['engine.undo_other_host', 'engine.undo_skipped_changed']
export const isLeftAlone = (r: UndoResult): boolean => !r.ok && !!r.error && LEFT_ALONE.includes(r.error)

const normAddress = (a?: string) => (a ?? '').replace(/\/+$/, '')

/**
 * Full is live while an entry that Undo really takes back (the sign-in profile block or the
 * SSH key) is still in place for the Home Assistant this wizard is connected to. The working
 * folder is not such an entry: Undo leaves it, so it says nothing about the access.
 */
export const isFullLive = (entries: JournalEntry[] | null | undefined, baseUrl: string | undefined): boolean =>
  !!baseUrl && !!entries?.some((e) => (e.kind === 'profile' || e.kind === 'ssh_key') && !e.undone && normAddress(e.params.address) === normAddress(baseUrl))

/**
 * An entry made for the Home Assistant this wizard is connected to. Entries from older state
 * files carry no address: they cannot be told apart, so they count (a finished set-up of an
 * existing person must not vanish from the last page).
 */
export const forThisHome = (e: JournalEntry, baseUrl: string | undefined): boolean =>
  !e.params?.address || (!!baseUrl && normAddress(e.params.address) === normAddress(baseUrl))

/**
 * "Undo everything" stays with the Home Assistant this wizard is connected to: an entry made for
 * another one is left as it is (the engine reports it as engine.undo_other_host). Shown so before
 * the click, with the same note the engine gives after it.
 */
export const otherHomeResults = (entries: JournalEntry[] | null | undefined, baseUrl: string | undefined): UndoResult[] =>
  undoableEntries(entries ?? [])
    .filter((e) => !forThisHome(e, baseUrl))
    .map((e) => ({ id: e.id, ok: false, error: 'engine.undo_other_host' }))

/** The newest entry of a kind that is still in place for this Home Assistant. */
export const newestLive = (entries: JournalEntry[] | null | undefined, kind: string, baseUrl: string | undefined): JournalEntry | undefined =>
  [...(entries ?? [])].reverse().find((e) => e.kind === kind && !e.undone && forThisHome(e, baseUrl))
