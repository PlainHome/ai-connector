import { describe, expect, it } from 'vitest'
import { backupsPage } from './backups.ts'

describe('backupsPage: the Backups page as a pure function of the view and one click', () => {
  it('covers all 16 combinations', () => {
    for (const automatic of [false, true]) {
      for (const existing of [false, true]) {
        for (const kit of [false, true]) {
          for (const pressed of [false, true]) {
            const label = `automatic=${automatic} existing=${existing} kit=${kit} pressed=${pressed}`
            const p = backupsPage({ automatic, existing, kitNeeded: kit, pressedTurnOn: pressed })
            const mode = existing ? 'existing' : automatic ? 'on' : 'offer'
            expect(p.mode, label).toBe(mode)
            expect(p.showKit, label).toBe(kit)
            expect(p.kitRequired, label).toBe(kit && automatic)
            // Next sends what Home Assistant has: never turns backups on by itself.
            expect(p.sendAutomatic, label).toBe(automatic)
            expect(p.nextKey, label).toBe(mode === 'offer' ? 'ui.backups.skip' : 'ui.common.next')
            expect(p.hintKey, label).toBe('ui.backups.hint_kit')
          }
        }
      }
    }
  })
})
