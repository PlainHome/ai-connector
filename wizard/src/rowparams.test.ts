import { describe, expect, it } from 'vitest'
import { plainParams, shortName } from './rowparams.ts'

describe('plainParams', () => {
  it('shortens every place to its own name and keeps the full place for Details', () => {
    const r = plainParams({ file: 'C:\\Users\\Anne\\.claude.json', folder: '/home/anne/ha-config/', assistant: 'Claude', count: 2, address: 'http://ha.local:8123' })
    expect(r.params).toEqual({ file: '.claude.json', folder: 'ha-config', assistant: 'Claude', count: 2, address: 'http://ha.local:8123' })
    expect(r.places).toEqual([{ key: 'file', value: 'C:\\Users\\Anne\\.claude.json' }, { key: 'folder', value: '/home/anne/ha-config/' }])
  })
  it('a value that is only a name has no Details', () => {
    expect(plainParams({ backup_file: 'plainhome-ai-connector safety backup', file: '' }).places).toEqual([])
  })
  it('works for the entries of earlier builds (they carry full paths too)', () => {
    expect(plainParams({ previous_file: '/home/u/.claude.json.2026-11-21' }).params.previous_file).toBe('.claude.json.2026-11-21')
  })
  it('shortName', () => {
    expect(shortName('~/.ssh/ha')).toBe('ha')
    expect(shortName('///')).toBe('///')
    expect(shortName('a b\\c d')).toBe('c d')
  })
})
