import { describe, expect, it, vi } from 'vitest'
import { format, keysWithPrefix, makeT } from './i18n.ts'

describe('t', () => {
  it('fills placeholders', () => {
    expect(format('a {x} b {y}', { x: 1, y: 'two' })).toBe('a 1 b two')
  })
  it('throws in tests when a placeholder has no value', () => {
    expect(() => format('a {x} b {y}', { x: 1 })).toThrow(/\{y\}/)
    expect(() => format('at {host}')).toThrow(/\{host\}/)
  })
  it('in the program, never shows a raw placeholder and tidies the sentence', () => {
    expect(format('The login app at {host} did not let this program in.', {}, false)).toBe('The login app at did not let this program in.')
    expect(format('Remove the token "{name}" again. Done.', {}, false)).toBe('Remove the token again. Done.')
    expect(format('Mappen {folder}, som programmet lavede, er væk.', {}, false)).toBe('Mappen, som programmet lavede, er væk.')
    expect(format('Finish »{step}« first.', undefined, false)).toBe('Finish first.')
    expect(format('No placeholders here.', undefined, false)).toBe('No placeholders here.')
    expect(format('Der Ordner „{folder}“ wurde gelöscht.', {}, false)).toBe('Der Ordner wurde gelöscht.')
    expect(format('Folder „{folder}” został usunięty.', {}, false)).toBe('Folder został usunięty.')
  })
  it('renders a missing key visibly and warns instead of throwing', () => {
    const warn = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const t = makeT({})
    expect(t('nope.key')).toBe('[[nope.key]]')
    expect(warn).toHaveBeenCalled()
    warn.mockRestore()
  })
  it('orders numbered keys naturally, words after numbers', () => {
    const texts = { 'p.heading': 'h', 'p.10': 'x', 'p.2': 'x', 'p.1': 'x', 'p.token_scope': 'x', 'q.1': 'x' }
    expect(keysWithPrefix(texts, 'p.')).toEqual(['p.1', 'p.2', 'p.10', 'p.token_scope'])
  })
})

describe('window variants', () => {
  const texts = { 'a.b': 'tab text', 'a.b.window': 'window text', 'a.c': 'plain', 'p.1': 'one', 'p.1.window': 'one in a window' }
  it('picks the variant only in a window, and falls back to the key', () => {
    expect(makeT(texts)('a.b')).toBe('tab text')
    expect(makeT(texts, 'window')('a.b')).toBe('window text')
    expect(makeT(texts, 'window')('a.c')).toBe('plain')
  })
  it('keeps variants out of prefix lists', () => {
    expect(keysWithPrefix(texts, 'p.')).toEqual(['p.1'])
  })
})

// Every English text of the wizard is used somewhere, or is on this short list
// with the reason. A dead text is one a translator reads for nothing.
import promiseTexts from '../../catalog/locales/en/promise.json'
import stepTexts from '../../catalog/locales/en/steps.json'
import uiTexts from '../../catalog/locales/en/ui.json'

const sources = import.meta.glob(['./**/*.{ts,tsx}', '!./**/*.test.{ts,tsx}', '!./test/**'], { query: '?raw', import: 'default', eager: true }) as Record<string, string>

// Keys that code builds from a list of values, or that the program (not the
// wizard) fills in, written as a prefix and why.
const DYNAMIC: Record<string, string> = {
  'ui.status.': 'step status, built from the status word',
  'ui.row.place.': 'the name of a place in a row\'s Details, built from the parameter name',
  'ui.try.chip.': 'state of an assistant in the guided last part, built from the state word',
  'ui.try.folder.': 'how to open the folder, per assistant id',
  'ui.try.good.': 'what a good answer looks like, built from the level and a number',
  'ui.try.level.': 'the access level, built from its id',
  'ui.plan.state.': 'row state, built from the state word',
  'ui.assistant.': 'per assistant, built from the assistant id',
  'ui.domain.': 'device kinds, built from Home Assistant domains',
  'ui.risk.': 'risk sentence per device kind',
  'ui.expose.kind.': 'what an assistant could do with an entry, built from its kind',
  'ui.backups.place.': 'a backup location, built from its kind',
  'ui.done.control.': 'example sentences, built from a number',
  'ui.done.full.': 'example sentences, built from a number',
  'ui.theme.': 'theme switch buttons, built from the theme name',
  'ui.access.control.': 'access card parts, built from the part name',
  'ui.access.short.': 'the three short lines of an access card, built from the part name',
  'ui.access.can_': 'access card headings, built from the part name',
  'ui.access.limit_': 'access card headings, built from the part name',
  'ui.access.token_': 'access card headings, built from the part name',
  'ui.access.wrong_': 'access card headings, built from the part name',
  'ui.access.stop_': 'access card headings, built from the part name',
  'ui.connect.takeback_': 'undo panel after a failed try, built from kind + part',
  'ui.connect.earlier_': 'undo panel for an earlier try, built from kind + part',
  'ui.access.full.': 'access card parts, built from the part name',
  'ui.signin.how.': 'numbered list, found by prefix',
  'ui.install.need.': 'numbered list, found by prefix',
  'ui.install.step.': 'numbered list, found by prefix',
  'ui.install.pi.': 'numbered list, found by prefix',
  'ui.install.check.': 'numbered list, found by prefix',
  'ui.install.state.': 'install state, built from the state word',
  'ui.assistants.cost.': 'cost line, built from the plan need',
  'ui.assistants.found.': 'how an app was found',
  'ui.assistants.account.': 'numbered list',
  'ui.backups.provider.': 'per provider',
  'ui.backups.will.': 'list of what turning on does',
  'ui.check.fact.': 'fact labels',
  'ui.check.install.': 'installation kind, built from the kind',
  'ui.backup.point.': 'numbered list',
  'ui.backup.done_detail.': 'built from the backup outcome',
  'ui.backup.copy.': 'copy block parts',
  'ui.common.copy_line.': 'lines of the copied details',
  'ui.guide.group.': 'headings of the groups of ideas, built from the group id',
  'ui.guide.idea.': 'the ideas, named by text_key in catalog/ideas.json',
  'ui.guide.need.': 'what an idea will probably need, named by needs_key in catalog/ideas.json',
  'ui.guide.board.': 'the example boards: caption, name and sentence, built from the board id',
  'ui.boards.': 'the words inside the example boards, built where the boards are drawn',
  'ui.promise.': 'the dialog reads the data file and builds keys from its ids',
  'ui.rail.': 'rail labels',
  'step.': 'step titles, built from the step id',
  'welcome.does.': 'welcome list, found by prefix',
  'welcome.changes.': 'welcome list, found by prefix',
  'welcome.never.': 'welcome list, found by prefix',
}

describe('texts are used', () => {
  it('every English key is used in the wizard, built by a known pattern, or a variant of one', () => {
    const code = Object.values(sources).join('\n')
    const all = { ...uiTexts, ...stepTexts, ...promiseTexts } as Record<string, string>
    const unused = Object.keys(all).filter((k) => {
      const noWindow = k.replace(/\.window$/, '')
      // a plural form counts as its base only when the other form exists
      const plural = /\.(one|other)$/.test(noWindow) && (`${noWindow.replace(/\.(one|other)$/, '')}.one` in all)
      const base = plural ? noWindow.replace(/\.(one|other)$/, '') : noWindow
      if (code.includes(`'${base}'`) || code.includes(`"${base}"`) || code.includes(`\`${base}\``)) return false
      return !Object.keys(DYNAMIC).some((p) => base.startsWith(p))
    })
    expect(unused).toEqual([])
  })
})

// What a person reads says "access key". The only "token" left is Home Assistant's own label for its list.
describe('wording', () => {
  it('no English text a person reads says "access token" or "the token", except Home Assistant\'s own label', () => {
    const bad: string[] = []
    for (const [k, v] of Object.entries({ ...uiTexts, ...stepTexts })) {
      const text = v.replaceAll('Long-lived access tokens', '')
      if (/\btokens?\b/i.test(text)) bad.push(k)
    }
    expect(bad).toEqual([])
  })

  it('choosing again does not promise new access keys: the program checks and changes only what is needed', () => {
    const t = (uiTexts as Record<string, string>)['ui.connect.already_done_body']
    expect(t).toContain('If you choose again, the program checks everything and only changes what is needed.')
    expect(t).not.toMatch(/new access keys/i)
  })
})
