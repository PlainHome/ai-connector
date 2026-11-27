import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const next = () => screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement

describe('Find', () => {
  it('lists discovered instances and connects to the one picked', async () => {
    const c = fakeClient(makeState('find'), {})
    c.discover.mockResolvedValue({ instances: [{ name: 'Home', base_url: BASE, version: '2026.11.1' }] })
    c.findConnect.mockImplementation(async (url: string) => {
      c.engine.setStep('find', 'done')
      return { base_url: url, onboarded: true }
    })
    await renderApp(c)
    expect(next().disabled).toBe(true)
    fireEvent.click(await screen.findByRole('button', { name: new RegExp(T('ui.find.use_this')) }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith(BASE, true))
    expect(await screen.findByText(T('ui.find.connected', { address: BASE }))).toBeTruthy()
    expect(next().disabled).toBe(false)
  })

  it('puts Continue in focus after "Use this one", and brings the notice into view', async () => {
    const spy = vi.fn()
    Element.prototype.scrollIntoView = spy
    const c = fakeClient(makeState('find'), {})
    c.discover.mockResolvedValue({ instances: [{ name: 'Home', base_url: BASE, version: '2026.11.1' }] })
    c.findConnect.mockImplementation(async (url: string) => {
      c.engine.setStep('find', 'done')
      return { base_url: url, onboarded: true }
    })
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: new RegExp(T('ui.find.use_this')) }))
    await screen.findByText(T('ui.find.connected', { address: BASE }))
    await waitFor(() => expect(document.activeElement).toBe(next()))
    expect(spy).toHaveBeenCalled()
    delete (Element.prototype as { scrollIntoView?: unknown }).scrollIntoView
  })

  it('does not take the focus from the address field while the person types', async () => {
    const c = fakeClient(makeState('find', { discovery_enabled: false }))
    c.findConnect.mockImplementation(async (url: string) => {
      c.engine.setStep('find', 'done')
      return { base_url: url, onboarded: true }
    })
    await renderApp(c)
    const field = screen.getByLabelText(T('ui.find.address_label'))
    fireEvent.change(field, { target: { value: BASE } })
    ;(field as HTMLInputElement).focus()
    fireEvent.submit(field.closest('form')!)
    await screen.findByText(T('ui.find.connected', { address: BASE }))
    await waitFor(() => expect(next().disabled).toBe(false))
    expect(document.activeElement).toBe(field)
  })

  it('does not search when discovery is off; the typed address is used', async () => {
    const c = fakeClient(makeState('find', { discovery_enabled: false }))
    await renderApp(c)
    expect(c.discover).not.toHaveBeenCalled()
    fireEvent.change(screen.getByLabelText(T('ui.find.address_label')), { target: { value: ' http://10.0.0.5:8123 ' } })
    fireEvent.click(screen.getByRole('button', { name: T('ui.find.connect') }))
    await waitFor(() => expect(c.findConnect).toHaveBeenCalledWith('http://10.0.0.5:8123', false))
  })

  it('explains an unfinished first-time setup, links to the address and keeps Continue off', async () => {
    const c = fakeClient(makeState('find', { discovery_enabled: false }))
    c.findConnect.mockResolvedValue({ base_url: BASE, onboarded: false })
    await renderApp(c)
    fireEvent.change(screen.getByLabelText(T('ui.find.address_label')), { target: { value: BASE } })
    fireEvent.click(screen.getByRole('button', { name: T('ui.find.connect') }))
    expect(await screen.findByText(T('ui.find.not_onboarded'))).toBeTruthy()
    const link = screen.getByRole('link', { name: new RegExp(T('ui.find.not_onboarded_link', { address: BASE }).replace(/[.*+?^${}()|[\]\\/]/g, '\\$&')) })
    expect(link.getAttribute('href')).toBe(BASE)
    expect(link.getAttribute('target')).toBe('_blank')
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
    expect(next().disabled).toBe(true)
  })

  it('shows a connect error in plain words', async () => {
    const c = fakeClient(makeState('find', { discovery_enabled: false }))
    c.findConnect.mockRejectedValue(new ApiError(502, 'test.engine.error.unreachable'))
    await renderApp(c)
    fireEvent.change(screen.getByLabelText(T('ui.find.address_label')), { target: { value: 'x' } })
    fireEvent.click(screen.getByRole('button', { name: T('ui.find.connect') }))
    const alert = await screen.findByRole('alert')
    expect(within(alert).getByText(T('test.engine.error.unreachable'))).toBeTruthy()
  })

  it('falls back to a generic sentence for an unknown error key', async () => {
    const c = fakeClient(makeState('find', { discovery_enabled: false }))
    c.findConnect.mockRejectedValue(new ApiError(500, 'engine.not.in.fixture'))
    await renderApp(c)
    fireEvent.change(screen.getByLabelText(T('ui.find.address_label')), { target: { value: 'x' } })
    fireEvent.click(screen.getByRole('button', { name: T('ui.find.connect') }))
    expect(await screen.findByText(T('ui.common.error_generic_readonly'))).toBeTruthy()
  })

  it('while discovery is on, a calm note about the network question shows before any result', async () => {
    const c = fakeClient(makeState('find'))
    c.discover.mockReturnValue(new Promise(() => {}))
    await renderApp(c)
    openFolds()
    expect(screen.getByText(T('ui.find.network_note'))).toBeTruthy()
    expect(await screen.findByText(T('ui.find.searching'))).toBeTruthy()
  })

  it('no network note when discovery is off', async () => {
    await renderApp(fakeClient(makeState('find', { discovery_enabled: false })))
    expect(screen.queryByText(T('ui.find.network_note'))).toBeNull()
  })
})
