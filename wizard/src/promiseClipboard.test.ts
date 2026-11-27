import { readdirSync, readFileSync, statSync } from 'node:fs'
import { join } from 'node:path'
import { describe, expect, it } from 'vitest'
import promise from '../../catalog/locales/en/promise.json'

// What the program puts on the clipboard is written in the promise ("The clipboard"). Every wizard
// source file that copies something must be named here, with the words the promise has to use for
// what it copies. A new place that copies fails this test until the promise and this list say so.
const COPIES: Record<string, string[]> = {
  'components/useCopy.ts': ['sentence to give your assistant'], // First prompts, Dashboard ideas, the "try it" sentence
  'components/TryCards.tsx': ['sentence to give your assistant'], // the "try it" sentence
  'components/ErrorNotice.tsx': ['details for a helper'],
  'components/BackupCopy.tsx': ['path of the backup copy'],
}
// Files that only use useCopy (they hold no clipboard call themselves).
const USERS = ['components/IdeaCard.tsx', 'components/boards/BoardCopy.tsx']

function walk(dir: string, out: string[] = []): string[] {
  for (const n of readdirSync(dir)) {
    const p = join(dir, n)
    if (statSync(p).isDirectory()) walk(p, out)
    else out.push(p)
  }
  return out
}

describe('the written promise about the clipboard matches the code', () => {
  const root = __dirname
  const src = walk(root).filter((f) => /\.tsx?$/.test(f) && !f.includes('.test.'))
  const rel = (f: string) => f.slice(root.length + 1).replaceAll('\\', '/')
  const text = promise['ui.promise.kept.clipboard.what']

  it('every file that writes to the clipboard, or uses the shared copy, is known here', () => {
    const writers = src.filter((f) => /clipboard\.writeText|\.clipboard\b/.test(readFileSync(f, 'utf8')) && !/^api\//.test(rel(f))).map(rel).sort()
    expect(writers).toEqual(Object.keys(COPIES).sort())
    const users = src.filter((f) => /\buseCopy\(/.test(readFileSync(f, 'utf8')) && rel(f) !== 'components/useCopy.ts').map(rel).sort()
    expect(users).toEqual([...USERS].sort())
  })

  it('the promise says each kind of text that is copied', () => {
    for (const [file, words] of Object.entries(COPIES)) for (const w of words) expect(text, `${file}: ${w}`).toContain(w)
  })
})
