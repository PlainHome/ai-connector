import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
import { focusables } from '../promise.ts'
import { fakeClient, makePromise, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const openFromRail = () => fireEvent.click(screen.getAllByRole('button', { name: T('ui.promise.rail_link') })[0])

describe('the page "what this program sends and stores"', () => {
  it('is reachable from every step, in the rail foot and the narrow-screen footer', async () => {
    for (const step of ['welcome', 'install', 'find', 'access', 'done'] as const) {
      const { unmount } = await renderApp(fakeClient(makeState(step)))
      const links = screen.getAllByRole('button', { name: T('ui.promise.rail_link') })
      expect(links.map((l) => l.closest('.side, .narrow-foot')?.className.split(' ')[0]).sort(), step).toEqual(['narrow-foot', 'side'])
      unmount()
    }
  })

  it('opens as a dialog over the step, keeps the place, and says everything in the promised order', async () => {
    const c = fakeClient(makeState('find'))
    await renderApp(c)
    openFromRail()
    const dialog = await screen.findByRole('dialog', { name: T('ui.promise.title') })
    expect(dialog.getAttribute('aria-modal')).toBe('true')
    await waitFor(() => expect(c.getPromise).toHaveBeenCalledWith('en'))
    await within(dialog).findByText(T('ui.promise.connects.heading'))
    // the promise first, then the sections in the promised order
    expect(dialog.textContent!.indexOf(T('ui.promise.l1'))).toBeLessThan(dialog.textContent!.indexOf(T('ui.promise.connects.heading')))
    expect(within(dialog).getAllByRole('heading', { level: 3 }).map((h) => h.textContent)).toEqual([
      T('ui.promise.top.heading'), T('ui.promise.connects.heading'), T('ui.promise.asks.heading'), T('ui.promise.saves.heading'),
      T('ui.promise.window.heading'), T('ui.promise.check.heading'),
    ])
    // what is asked of Home Assistant, in its own section, with the install at the Full level marked
    expect(within(dialog).getByText(T('ui.promise.asks.ssh_app.what'))).toBeTruthy()
    expect(within(dialog).getByText(T('ui.promise.asks.level_full'))).toBeTruthy()
    // what the window or browser keeps
    expect(within(dialog).getByText(T('ui.promise.kept.language_flag.goes'))).toBeTruthy()
    expect(within(dialog).getByText('plainhome-ai-connector.lang-chosen')).toBeTruthy()
    // the limit of the tests is said, not hidden
    expect(within(dialog).getByText(T('ui.promise.check.2b'))).toBeTruthy()
    // the four lines
    for (const k of ['l1', 'l2', 'l3', 'l4']) expect(within(dialog).getByText(T(`ui.promise.${k}`))).toBeTruthy()
    // a destination with its address, from the data
    expect(within(dialog).getByText('version.home-assistant.io:443')).toBeTruthy()
    // the paths for this system, resolved by the engine, and the secret answer
    expect(within(dialog).getByText('C:\\Users\\anne\\.claude.json')).toBeTruthy()
    expect(within(dialog).getByText(T('ui.promise.secret.ha_access'))).toBeTruthy()
    // a file that is not made on this kind of computer says so
    expect(within(dialog).getByText(T('ui.promise.saves.not_here'))).toBeTruthy()
    // the measurement, with its date, in the page's language
    expect(within(dialog).getByText(T('ui.promise.window.windows', { date: '2026-11-23' }))).toBeTruthy()
    expect(within(dialog).getByText('Seen once.')).toBeTruthy()
    // where the log is
    expect(within(dialog).getByText(T('ui.promise.check.3', { log: 'C:\\Users\\anne\\AppData\\Local\\plainhome-ai-connector\\plainhome-ai-connector.log' }))).toBeTruthy()
    // reading the page changed nothing and left the step where it was
    expect(c.goto).not.toHaveBeenCalled()
    expect(c.engine.get().current).toBe('find')
    expect(screen.getByRole('heading', { level: 1, hidden: true }).textContent).toBe(T('step.find.title'))
  })

  it('moves focus in, keeps Tab inside, closes on Escape and gives focus back', async () => {
    await renderApp(fakeClient(makeState('welcome')))
    const opener = screen.getAllByRole('button', { name: T('ui.promise.rail_link') })[0]
    opener.focus()
    fireEvent.click(opener)
    const dialog = await screen.findByRole('dialog', { name: T('ui.promise.title') })
    await within(dialog).findByText(T('ui.promise.connects.heading'))
    expect(dialog.contains(document.activeElement)).toBe(true)
    expect(document.activeElement?.id).toBe('promise-title')

    // the page behind cannot be reached while the dialog is open
    expect(document.querySelector('.app')?.hasAttribute('inert')).toBe(true)

    // Tab from the last control wraps to the first, Shift+Tab from the heading wraps to the last
    const items = focusables(dialog)
    expect(items.length).toBeGreaterThan(0)
    const title = document.getElementById('promise-title')!
    title.focus()
    fireEvent.keyDown(title, { key: 'Tab', shiftKey: true })
    expect(document.activeElement).toBe(items[items.length - 1])
    fireEvent.keyDown(items[items.length - 1], { key: 'Tab' })
    expect(document.activeElement).toBe(items[0])
    expect(dialog.contains(document.activeElement)).toBe(true)

    fireEvent.keyDown(document.activeElement ?? document.body, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(document.activeElement).toBe(opener)
    expect(document.querySelector('.app')?.hasAttribute('inert')).toBe(false)
  })

  it('Escape and Tab still work after a click on plain text in the panel (focus falls to the page)', async () => {
    await renderApp(fakeClient(makeState('welcome')))
    const opener = screen.getAllByRole('button', { name: T('ui.promise.rail_link') })[0]
    opener.focus()
    fireEvent.click(opener)
    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText(T('ui.promise.connects.heading'))
    // a click on plain text: focus leaves every control
    ;(document.activeElement as HTMLElement | null)?.blur()
    expect(document.activeElement).toBe(document.body)
    // Tab from the page goes into the dialog, not to the page behind it
    fireEvent.keyDown(document.body, { key: 'Tab' })
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true))
    ;(document.activeElement as HTMLElement | null)?.blur()
    fireEvent.keyDown(document.body, { key: 'Tab', shiftKey: true })
    await waitFor(() => expect(dialog.contains(document.activeElement)).toBe(true))
    ;(document.activeElement as HTMLElement | null)?.blur()
    fireEvent.keyDown(document.body, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    await waitFor(() => expect(document.activeElement).toBe(opener))
  })

  it('Shift+Tab from the panel itself (what a click on text gives) wraps to the last control, Tab to the first', async () => {
    await renderApp(fakeClient(makeState('welcome')))
    fireEvent.click(screen.getAllByRole('button', { name: T('ui.promise.rail_link') })[0])
    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText(T('ui.promise.connects.heading'))
    const items = focusables(dialog)
    dialog.focus()
    expect(document.activeElement).toBe(dialog)
    fireEvent.keyDown(dialog, { key: 'Tab', shiftKey: true })
    expect(document.activeElement).toBe(items[items.length - 1])
    dialog.focus()
    fireEvent.keyDown(dialog, { key: 'Tab' })
    expect(dialog.contains(document.activeElement) && document.activeElement !== dialog).toBe(true)
  })

  it('the close button goes back to the wizard, and the Welcome page links to it too', async () => {
    await renderApp(fakeClient(makeState('welcome')))
    fireEvent.click(screen.getByRole('button', { name: T('ui.promise.link') }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: T('ui.promise.close_label') }))
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })

  it('on a Mac it says the window is not measured; in the browser it says the web view is not in use', async () => {
    const c = fakeClient(makeState('welcome'), {
      getPromise: async () => makePromise({ system: 'darwin', window: { backend: 'webkit', maker: 'Apple', date: '', status: 'not_measured', items: [] } }),
    })
    await renderApp(c)
    openFromRail()
    const dialog = await screen.findByRole('dialog')
    await within(dialog).findByText(T('ui.promise.window.darwin'))
    expect(within(dialog).getByText(T('ui.promise.window.in_browser'))).toBeTruthy()
    expect(within(dialog).queryByText(/Microsoft configuration service/)).toBeNull()
  })

  it('says plainly when the lists could not be loaded, and changes nothing', async () => {
    const c = fakeClient(makeState('welcome'), { getPromise: async () => { throw new ApiError(500, 'error.internal') } })
    await renderApp(c)
    openFromRail()
    const dialog = await screen.findByRole('dialog')
    expect((await within(dialog).findByRole('alert')).textContent).toBe(T('ui.promise.failed'))
    expect(within(dialog).getByText(T('ui.promise.l4'))).toBeTruthy()
  })

  it('asks for the lists in the page language', async () => {
    const c = fakeClient(makeState('welcome'))
    await renderApp(c)
    openFromRail()
    await screen.findByRole('dialog')
    expect(c.getPromise).toHaveBeenCalledWith('en')
  })
})
