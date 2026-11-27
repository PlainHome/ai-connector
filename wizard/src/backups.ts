// Off-site copy providers and how their backup agents are recognised: Home
// Assistant names an agent "<integration domain>.<entry id>".
import type { BackupAgent, BackupsView } from './api/types.ts'

export const PROVIDERS = [
  { id: 'onedrive', link: 'add_onedrive' },
  { id: 'google_drive', link: 'add_google_drive' },
] as const
export type ProviderId = (typeof PROVIDERS)[number]['id']

export function agentFor(view: BackupsView, provider: ProviderId): BackupAgent | undefined {
  return view.agents.find((a) => a.id === provider || a.id.startsWith(`${provider}.`))
}

/** Agents to send: the chosen providers that exist, plus other agents already selected. */
export function agentsToSend(view: BackupsView, picked: Set<ProviderId>): string[] {
  const providerIds = new Set(PROVIDERS.map((p) => agentFor(view, p.id)?.id).filter(Boolean))
  const out = view.agents.filter((a) => a.selected && !providerIds.has(a.id)).map((a) => a.id)
  for (const p of picked) {
    const a = agentFor(view, p)
    if (a) out.push(a.id)
  }
  return out
}

export function initialPicked(view: BackupsView): Set<ProviderId> {
  return new Set(PROVIDERS.filter((p) => agentFor(view, p.id)?.selected).map((p) => p.id))
}

/** How many automatic backups Home Assistant keeps once this program turns them
 *  on. It must match engine.BackupCopiesKept in internal/engine until the engine
 *  reports the number itself; this is the only place in wizard/src that has it. */
export const BACKUP_COPIES_KEPT = 3

export interface BackupsPageInput {
  automatic: boolean
  existing: boolean
  kitNeeded: boolean
  pressedTurnOn: boolean
}

export interface BackupsPage {
  /** existing: settings someone else made, left alone; on: this program's
   *  settings are in place; offer: nothing set up, "Turn on" is offered. */
  mode: 'existing' | 'on' | 'offer'
  showKit: boolean
  /** Next waits for the proof of the emergency kit (KitProof). */
  kitRequired: boolean
  /** What Next sends as automatic: what Home Assistant already has. Next never
   *  turns backups on; only the "Turn on" button does. */
  sendAutomatic: boolean
  nextKey: string
  hintKey: string
}

/** The Backups page as a pure function of the view and the one click; every
 *  combination renders something true and can be finished. */
export function backupsPage(i: BackupsPageInput): BackupsPage {
  const mode = i.existing ? 'existing' : i.automatic ? 'on' : 'offer'
  return {
    mode,
    showKit: i.kitNeeded,
    kitRequired: i.kitNeeded && i.automatic,
    sendAutomatic: i.automatic,
    nextKey: mode === 'offer' ? 'ui.backups.skip' : 'ui.common.next',
    hintKey: 'ui.backups.hint_kit',
  }
}
