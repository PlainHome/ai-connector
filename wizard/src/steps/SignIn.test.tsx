import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

vi.mock('../navigate.ts', () => ({ navigate: vi.fn() }))
const { navigate } = await import('../navigate.ts')

afterEach(() => {
  window.history.replaceState(null, '', '/')
  vi.mocked(navigate).mockClear()
})

describe('Sign in', () => {
  it('explains the password is typed on Home Assistant, then goes there in this tab', async () => {
    const c = fakeClient(makeState('signin'))
    await renderApp(c)
    expect(screen.getByText(T('ui.signin.password_note'))).toBeTruthy()
    expect((screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: T('ui.signin.open') }))
    await waitFor(() => expect(navigate).toHaveBeenCalledWith(`${BASE}/auth/authorize?x=1`))
    expect(c.signInBegin).toHaveBeenCalled()
  })

  it('shows the failure and a retry when loaded with ?signin=failed, and cleans the address', async () => {
    window.history.replaceState(null, '', '/?signin=failed')
    await renderApp(fakeClient(makeState('signin')))
    expect(screen.getByText(T('ui.signin.failed'))).toBeTruthy()
    expect(screen.getByRole('button', { name: T('ui.signin.retry') })).toBeTruthy()
    expect(window.location.search).toBe('')
  })

  it('can continue once signed in', async () => {
    const s = makeState('signin', { signed_in: true })
    await renderApp(fakeClient({ ...s, steps: { ...s.steps, signin: 'done' } }))
    expect(screen.getByText(T('ui.signin.done'))).toBeTruthy()
    expect((screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement).disabled).toBe(false)
  })

  it('refuses to navigate to a non-http sign-in address and says so', async () => {
    const c = fakeClient(makeState('signin'))
    c.signInBegin.mockResolvedValue({ authorize_url: 'javascript:alert(1)' })
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('ui.signin.open') }))
    expect(await screen.findByText(T('ui.common.bad_link'))).toBeTruthy()
    expect(navigate).not.toHaveBeenCalled()
  })

  it('refuses a sign-in address on another host than the chosen Home Assistant', async () => {
    const c = fakeClient(makeState('signin'))
    c.signInBegin.mockResolvedValue({ authorize_url: 'http://evil.test/auth/authorize?x=1' })
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('ui.signin.open') }))
    expect(await screen.findByText(T('ui.common.bad_link'))).toBeTruthy()
    expect(navigate).not.toHaveBeenCalled()
  })

  it('shows a begin error', async () => {
    const c = fakeClient(makeState('signin'))
    c.signInBegin.mockRejectedValue(new ApiError(500, 'test.engine.error.unreachable'))
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('ui.signin.open') }))
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
    expect(navigate).not.toHaveBeenCalled()
  })
})
