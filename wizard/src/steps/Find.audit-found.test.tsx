// HIGH-05, the wizard half (written by the reviewer): the engine must be told whether
// an address was typed by the person (found: false) or picked from the list the
// search made (found: true). The flag is never guessed from the address.
import { fireEvent, screen, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const pick = async () => fireEvent.click(await screen.findByRole('button', { name: new RegExp(T('ui.find.use_this')) }))
const typeAndSubmit = (value: string) => {
  fireEvent.change(screen.getByLabelText(T('ui.find.address_label')), { target: { value } })
  fireEvent.click(screen.getByRole('button', { name: T('ui.find.connect') }))
}

function withList() {
  const c = fakeClient(makeState('find'), {})
  c.discover.mockResolvedValue({ instances: [{ name: 'Home', base_url: BASE, version: '2026.11.1' }] })
  return c
}

describe('Find: where the address came from', () => {
  it('a typed address is sent with found: false', async () => {
    const c = fakeClient(makeState('find', { discovery_enabled: false }))
    await renderApp(c)
    typeAndSubmit(' http://10.0.0.5:8123 ')
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith('http://10.0.0.5:8123', false))
    expect(c.findConnect).toHaveBeenCalledTimes(1)
  })

  it('a typed address that equals a listed one is still found: false', async () => {
    const c = withList()
    await renderApp(c)
    await screen.findByRole('button', { name: new RegExp(T('ui.find.use_this')) })
    typeAndSubmit(BASE)
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith(BASE, false))
    expect(c.findConnect).toHaveBeenCalledTimes(1)
  })

  it('a card from the list is sent with found: true', async () => {
    const c = withList()
    await renderApp(c)
    await pick()
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith(BASE, true))
    expect(c.findConnect).toHaveBeenCalledTimes(1)
  })

  it('the flag is not sticky: picked, then typed, then picked again', async () => {
    const c = withList()
    await renderApp(c)
    await pick()
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(1))
    typeAndSubmit('http://10.0.0.9:8123')
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(2))
    await pick()
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(3))
    expect(c.findConnect.mock.calls).toEqual([
      [BASE, true],
      ['http://10.0.0.9:8123', false],
      [BASE, true],
    ])
  })

  it('"Check again" after an unfinished setup repeats a typed address as found: false', async () => {
    const c = fakeClient(makeState('find', { discovery_enabled: false }))
    c.findConnect.mockResolvedValue({ base_url: BASE, onboarded: false })
    await renderApp(c)
    typeAndSubmit(BASE)
    await screen.findByText(T('ui.find.not_onboarded'))
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.check_again') }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(2))
    expect(c.findConnect.mock.calls).toEqual([
      [BASE, false],
      [BASE, false],
    ])
  })

  it('"Check again" after an unfinished setup repeats a picked card as found: true', async () => {
    const c = withList()
    c.findConnect.mockResolvedValue({ base_url: BASE, onboarded: false })
    await renderApp(c)
    await pick()
    await screen.findByText(T('ui.find.not_onboarded'))
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.check_again') }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(2))
    expect(c.findConnect.mock.calls).toEqual([
      [BASE, true],
      [BASE, true],
    ])
  })

  it('after a failed try, trying the same card again sends found: true, and the same typed text found: false', async () => {
    const c = withList()
    c.findConnect.mockRejectedValue(new ApiError(502, 'test.engine.error.unreachable'))
    await renderApp(c)
    await pick()
    await screen.findByRole('alert')
    await pick()
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(2))
    typeAndSubmit(BASE)
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(3))
    typeAndSubmit(BASE)
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledTimes(4))
    expect(c.findConnect.mock.calls).toEqual([
      [BASE, true],
      [BASE, true],
      [BASE, false],
      [BASE, false],
    ])
  })
})
