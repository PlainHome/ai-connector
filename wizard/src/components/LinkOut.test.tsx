import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { Assistant } from '../api/types.ts'
import { fakeClient, LINKS, makeAssistant, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

describe('links out are http or https only', () => {
  it('a State.links entry with another scheme is not rendered as a link', async () => {
    const c = fakeClient(makeState('backup', { links: { ...LINKS, backup_overview: 'javascript:alert(1)' } }))
    c.backupStatus.mockResolvedValue({ state: 'done', name: 'x' })
    await renderApp(c)
    expect(await screen.findByText(T('ui.backup.see_link'))).toBeTruthy()
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.backup.see_link')) })).toBeNull()
    expect(document.querySelector('a[href^="javascript"]')).toBeNull()
  })

  it('a download URL that is data: or relative is not a link', async () => {
    const list: Assistant[] = [
      makeAssistant({ id: 'antigravity', download_url: 'data:text/html,x', sign_up_url: '', price_url: 'javascript:alert(1)' }),
      makeAssistant({ id: 'codex', download_url: '/relative', sign_up_url: 'data:x', price_url: '' }),
    ]
    const c = fakeClient(makeState('assistants'))
    c.getAssistants.mockResolvedValue({ assistants: list })
    await renderApp(c)
    await screen.findAllByText(T('ui.assistants.not_yet'))
    expect(document.querySelectorAll('#main a[target="_blank"]')).toHaveLength(0)
  })

  it('a problem link with an empty string is not a link', async () => {
    const c = fakeClient(makeState('check'))
    c.check.mockResolvedValue({
      facts: { version: '1', installation_type: 'x', is_admin: false, user_name: 'S', location_name: '', has_supervisor: true },
      ok: false,
      problems: [{ code: 'p', severity: 'block', text: 'test.engine.problem.not_admin', link: ' javascript:alert(1)' }],
    })
    await renderApp(c)
    await screen.findByText(T('test.engine.problem.not_admin'))
    expect(screen.queryByRole('link', { name: new RegExp(T('ui.check.problem_link')) })).toBeNull()
  })
})
