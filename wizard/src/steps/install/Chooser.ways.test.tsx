// Plan 2026-12-02-install-ways, Task 5: the chooser (steps/install/Chooser.tsx, shown by steps/Install.tsx
// when the engine reports no way). The engine's place route is client.installPlace(way, page).
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { beforeEach, describe, expect, it } from 'vitest'
import { T } from '../../test/fixture.ts'
import { renderApp } from '../../test/render.tsx'
import { SYSTEMS, engineAt } from '../../test/installways.ts'

const esc = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, '\\$&')
const card = (id: 'pi' | 'minipc' | 'vm') => screen.getByRole('button', { name: new RegExp(esc(T(`ui.install.way.${id}.title`))) })

beforeEach(() => sessionStorage.clear())

async function chooser(sys: 'windows' | 'darwin' | 'linux' = 'windows') {
  const c = engineAt('', 0, sys)
  await renderApp(c)
  await screen.findByRole('heading', { name: T('ui.install.way.heading') })
  return c
}

describe('the chooser', () => {
  it('the chooser offers three ways, the virtual machine marked advanced', async () => {
    await chooser()
    for (const id of ['pi', 'minipc', 'vm'] as const) expect(card(id)).toBeTruthy()
    expect(card('vm').textContent).toContain(T('ui.install.way.advanced'))
    expect(card('pi').textContent).not.toContain(T('ui.install.way.advanced'))
    expect(card('minipc').textContent).not.toContain(T('ui.install.way.advanced'))
    // each card carries its short sentence
    for (const id of ['pi', 'minipc', 'vm'] as const) expect(card(id).textContent).toContain(T(`ui.install.way.${id}.short`))
  })

  it('shows the ways in the order Raspberry Pi, mini PC, virtual machine', async () => {
    await chooser()
    const buttons = screen.getAllByRole('button')
    const at = (id: 'pi' | 'minipc' | 'vm') => buttons.indexOf(card(id))
    expect(at('pi')).toBeGreaterThanOrEqual(0)
    expect(at('pi')).toBeLessThan(at('minipc'))
    expect(at('minipc')).toBeLessThan(at('vm'))
  })

  it('offers all three ways on Windows, a Mac and Linux', async () => {
    for (const sys of SYSTEMS) {
      await chooser(sys)
      for (const id of ['pi', 'minipc', 'vm'] as const) expect(card(id), `${sys} ${id}`).toBeTruthy()
      cleanup()
    }
  })

  it('choosing a way saves the place', async () => {
    const c = await chooser()
    fireEvent.click(card('minipc'))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('minipc', 0))
    expect(await screen.findByRole('heading', { name: T('ui.install.minipc.need.title') })).toBeTruthy()
    expect(screen.queryByRole('heading', { name: T('ui.install.way.heading') })).toBeNull()
  })

  it('choosing the virtual machine way opens its outline and saves it', async () => {
    const c = await chooser()
    fireEvent.click(card('vm'))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('vm', 0))
    expect(await screen.findByRole('heading', { name: T('ui.install.vm.outline.title') })).toBeTruthy()
  })

  it('choosing the Raspberry Pi way opens part 1 of today\'s pages and saves it', async () => {
    const c = await chooser()
    fireEvent.click(card('pi'))
    await waitFor(() => expect(c.installPlace).toHaveBeenCalledWith('pi', 0))
    expect(await screen.findByRole('button', { name: T('ui.install.have_all') })).toBeTruthy()
    expect(sessionStorage.getItem('plainhome-ai-connector.install.part')).toBeNull()
  })

  it('the chooser has the way back to Find for a person who already has Home Assistant', async () => {
    const c = await chooser()
    fireEvent.click(screen.getByRole('button', { name: T('ui.install.have_one') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('find'))
  })

  it('with a way saved, the chooser does not show (a restart keeps the place)', async () => {
    await renderApp(engineAt('vm', 1))
    await screen.findByRole('heading', { level: 2, name: T('ui.install.watch_heading') })
    expect(screen.queryByRole('heading', { name: T('ui.install.way.heading') })).toBeNull()
  })

  it('the chooser shows its lead and no leftover placeholder', async () => {
    await chooser()
    expect(document.body.textContent).not.toMatch(/\{[A-Za-z0-9_]+\}/)
    expect(screen.getByText(T('ui.install.lead'))).toBeTruthy()
  })
})
