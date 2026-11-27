import { describe, expect, it } from 'vitest'
import { sameOrigin, safeUrl } from './url.ts'

describe('safeUrl', () => {
  it('accepts absolute http and https URLs', () => {
    expect(safeUrl('http://ha.local:8123/config')).toBe('http://ha.local:8123/config')
    expect(safeUrl('https://example.test/x?y=1')).toBe('https://example.test/x?y=1')
  })
  it('refuses everything else', () => {
    for (const bad of ['javascript:alert(1)', ' JavaScript:alert(1)', 'data:text/html,<b>x</b>', '/relative/path', 'relative', '', 'file:///etc/passwd', 'vbscript:x', undefined]) {
      expect(safeUrl(bad)).toBeNull()
    }
  })

  it('sameOrigin compares scheme, host and port the way browsers do', () => {
    expect(sameOrigin('http://ha.local:80/auth', 'http://ha.local')).toBe(true)
    expect(sameOrigin('https://HA.Local/x', 'https://ha.local:443')).toBe(true)
    expect(sameOrigin('http://ha.local:8123/', 'http://ha.local:8123')).toBe(true)
    expect(sameOrigin('http://[::1]:8123/auth/authorize', 'http://[0:0:0:0:0:0:0:1]:8123')).toBe(true)
    expect(sameOrigin('http://user:pw@ha.local:8123/x', 'http://ha.local:8123')).toBe(true)
    expect(sameOrigin('http://ha.local:8124/x', 'http://ha.local:8123')).toBe(false)
    expect(sameOrigin('https://ha.local:8123/x', 'http://ha.local:8123')).toBe(false)
    expect(sameOrigin('http://evil.test/x', 'http://ha.local')).toBe(false)
    expect(sameOrigin('javascript:alert(1)', 'http://ha.local')).toBe(false)
    expect(sameOrigin('http://ha.local', undefined)).toBe(false)
  })
})
