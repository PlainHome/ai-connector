import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { Facts } from '../api/types.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const facts: Facts = { version: '2026.11.1', installation_type: 'Home Assistant OS', is_admin: true, user_name: 'Sam', location_name: 'Home', has_supervisor: true }
const next = () => screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement

describe('Check', () => {
  it('shows the facts in plain words and lets the user continue when ok', async () => {
    const c = fakeClient(makeState('check'))
    c.check.mockImplementation(async () => {
      c.engine.setStep('check', 'done')
      return { facts, ok: true, problems: [] }
    })
    await renderApp(c)
    expect(await screen.findByText(T('ui.check.fact.user_admin', { name: 'Sam' }))).toBeTruthy()
    expect(screen.getByText('2026.11.1')).toBeTruthy()
    expect(next().disabled).toBe(false)
  })

  it('blocks on a blocking problem and shows its link and the info notes', async () => {
    const c = fakeClient(makeState('check'))
    c.check.mockResolvedValue({
      facts: { ...facts, is_admin: false },
      ok: false,
      problems: [
        { code: 'not_admin', severity: 'block', text: 'test.engine.problem.not_admin', link: `${BASE}/config/person` },
        { code: 'container', severity: 'info', text: 'test.engine.problem.container' },
      ],
    })
    await renderApp(c)
    expect(await screen.findByText(T('test.engine.problem.not_admin'))).toBeTruthy()
    expect(screen.getByText(T('test.engine.problem.container'))).toBeTruthy()
    const link = screen.getByRole('link', { name: new RegExp(T('ui.check.problem_link')) })
    expect(link.getAttribute('href')).toBe(`${BASE}/config/person`)
    expect(next().disabled).toBe(true)
  })

  it('shows a failed check', async () => {
    const c = fakeClient(makeState('check'))
    c.check.mockRejectedValue(new ApiError(502, 'test.engine.error.unreachable'))
    await renderApp(c)
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
    expect(next().disabled).toBe(true)
  })

  it('names the kind of installation in plain words and gives no fix hint while it still reads', async () => {
    const c = fakeClient(makeState('check'))
    let release: (v: { facts: Facts; ok: boolean; problems: [] }) => void = () => undefined
    c.check.mockImplementation(() => new Promise((r) => (release = r)))
    await renderApp(c)
    expect(screen.queryByText(T('ui.check.hint_next'))).toBeNull()
    release({ facts: { ...facts, installation_type: 'Home Assistant Container' }, ok: true, problems: [] })
    expect(await screen.findByText(T('ui.check.install.container'))).toBeTruthy()
  })
})
