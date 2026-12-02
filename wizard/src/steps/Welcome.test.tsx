import { fireEvent, screen, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { fakeClient, makeState, T, texts } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

describe('Welcome', () => {
  it('renders every does / changes / never text from the catalogue', async () => {
    await renderApp(fakeClient(makeState('welcome')))
    // the long lists are behind Details; the does list and the two warnings are in view
    expect(screen.queryByText(T('welcome.changes.token_scope'))).toBeNull()
    expect(screen.getByText(T('ui.welcome.key_warning'))).toBeTruthy()
    expect(screen.getByText(new RegExp(T('ui.welcome.never_short')))).toBeTruthy()
    openFolds()
    const keys = Object.keys(texts).filter((k) => /^welcome\.(does|changes|never)\./.test(k))
    expect(keys).toContain('welcome.changes.token_scope')
    for (const k of keys) expect(screen.getByText(T(k))).toBeTruthy()
    expect(screen.getByText(T('welcome.intro'))).toBeTruthy()
  })

  it('Start moves to Find through the engine', async () => {
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('welcome.start') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
    expect((await screen.findByRole('heading', { level: 1 })).textContent).toBe(T('step.find.title'))
  })

  it('the second way on goes to the install page, the first still goes to Find', async () => {
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    expect(screen.getByText(T('ui.welcome.install_short'))).toBeTruthy()
    openFolds()
    expect(screen.getByText(T('ui.welcome.install_body'))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.welcome.install_button') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('install'))
    expect((await screen.findByRole('heading', { level: 1 })).textContent).toBe(T('step.install.title'))
  })

  it('the install button no longer names the Raspberry Pi alone', async () => {
    await renderApp(fakeClient(makeState('welcome')))
    expect(T('ui.welcome.install_button')).not.toMatch(/raspberry/i)
    expect(T('ui.welcome.install_short')).toMatch(/mini PC/i)
    expect(screen.getByRole('button', { name: T('ui.welcome.install_button') })).toBeTruthy()
  })

  it('the install button leads to the chooser', async () => {
    const c = fakeClient(makeState('welcome')) // the engine has no saved way
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('ui.welcome.install_button') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('install'))
    expect(await screen.findByRole('heading', { name: T('ui.install.way.heading') })).toBeTruthy()
  })

  it('Start with an engine that works as the real one marks install skipped', async () => {
    const c = fakeClient(makeState('welcome'), {}, { strict: true })
    await renderApp(c)
    fireEvent.click(screen.getByRole('button', { name: T('welcome.start') }))
    await waitFor(() => expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(T('step.find.title')))
    expect(c.engine.get().steps.install).toBe('skipped')
  })
})
