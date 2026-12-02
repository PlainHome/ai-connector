import { cleanup, render, screen } from '@testing-library/react'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { afterEach, describe, expect, it } from 'vitest'
import installWaysData from '../../../../catalog/installways.json'
import { I18nContext, makeI18n } from '../../i18n.ts'
import { T, texts } from '../../test/fixture.ts'
import { Shot, type ShotId } from './index.ts'

// Plan 2026-12-02-install-ways, Task 4. The component is `Shot({ id })` in
// wizard/src/components/shots/Shot.tsx, re-exported (with the type ShotId) from
// index.ts. It looks the picture up by id in the catalogue's shot list
// (file, credit), so the test reads the same data: catalog/installways.json.
// The page that uses a Shot, and the rule "no picture on a system the page
// has not been tried on", are Task 5's (GuidedWay.ways.test.tsx).

afterEach(cleanup)

interface ShotData { id: string; file: string; credit: 'hai' | 'windows' | 'none'; width: number; height: number }
const SHOTS = (installWaysData as unknown as { shots: ShotData[] }).shots

// A type-level check, run by `tsc` (lint), not by vitest: ShotId is exactly these eight (pc_bootmenu was dropped).
const ALL_IDS = {
  win_smartscreen: true, win_setup: true, hai_choose: true, hai_admin: true, hai_stick: true,
  hai_done: true, live_disks: true, live_done: true,
} satisfies Record<ShotId, true>

const show = (id: ShotId) =>
  render(
    <I18nContext.Provider value={makeI18n(texts, 'en')}>
      <Shot id={id} />
    </I18nContext.Provider>,
  )

describe('Shot', () => {
  it('the data names exactly the eight shot ids (no pc_bootmenu)', () => {
    expect(SHOTS.map((s) => s.id).sort()).toEqual(Object.keys(ALL_IDS).sort())
  })

  it('every shot the data names renders an img with the catalogue alt text', () => {
    for (const s of SHOTS) {
      show(s.id as ShotId)
      const img = screen.getByRole('img', { name: T(`ui.install.shot.${s.id}.alt`) })
      const src = img.getAttribute('src') ?? ''
      expect(src.startsWith('/shots/'), `${s.id}: src ${src}`).toBe(true)
      expect(src.endsWith(s.file), `${s.id}: src ${src} is not ${s.file}`).toBe(true)
      expect(document.querySelectorAll('img')).toHaveLength(1)
      cleanup()
    }
  })

  it('the credit line sits under the picture', () => {
    for (const s of SHOTS.filter((x) => x.credit === 'hai' || x.credit === 'windows')) {
      show(s.id as ShotId)
      const img = screen.getByRole('img', { name: T(`ui.install.shot.${s.id}.alt`) })
      const credit = screen.getByText(T(`ui.install.shot.credit.${s.credit}`))
      const figure = img.closest('figure')
      expect(figure, `${s.id}: the img is not inside a <figure>`).not.toBeNull()
      expect(figure!.contains(credit), `${s.id}: credit is not in the same figure`).toBe(true)
      // under: the credit follows the img in document order
      expect(img.compareDocumentPosition(credit) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
      cleanup()
    }
  })

  // Seven shots are screens of Home Assistant Installer (credit hai); win_smartscreen is Windows' own window
  // (credit windows) and must not carry the Open Home Foundation line.
  it('every shot shows its own credit and only that one', () => {
    expect(SHOTS.length).toBe(8)
    for (const s of SHOTS) {
      expect(['hai', 'windows'], s.id).toContain(s.credit)
      expect(s.credit === 'windows', s.id).toBe(s.id === 'win_smartscreen')
      show(s.id as ShotId)
      expect(screen.getByText(T(`ui.install.shot.credit.${s.credit}`)), s.id).toBeTruthy()
      const other = s.credit === 'hai' ? 'windows' : 'hai'
      expect(screen.queryByText(T(`ui.install.shot.credit.${other}`)), `${s.id}: the ${other} credit must not show`).toBeNull()
      cleanup()
    }
  })

  it('no text exists for the dropped boot-menu picture', () => {
    expect(texts['ui.install.shot.pc_bootmenu.alt']).toBeUndefined()
  })

  it('the picture says it may look different', () => {
    for (const s of SHOTS) {
      const alt = T(`ui.install.shot.${s.id}.alt`)
      expect(alt, s.id).toMatch(/a newer version/i)
    }
  })

  it('the credit is not in code', () => {
    const walk = (dir: string, out: string[] = []): string[] => {
      for (const n of readdirSync(dir)) {
        const p = join(dir, n)
        if (statSync(p).isDirectory()) walk(p, out)
        else out.push(p)
      }
      return out
    }
    const root = join(__dirname, '..', '..')
    const files = walk(root).filter((f) => /\.(tsx?|css|html)$/.test(f) && !f.includes('.test.') && !f.endsWith(join('test', 'fixture.ts')))
    expect(files.length).toBeGreaterThan(20)
    expect(files.filter((f) => readFileSync(f, 'utf8').includes('Open Home Foundation'))).toEqual([])
  })
})
