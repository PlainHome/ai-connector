import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { BASE, fakeClient, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const IDS = ['a', 'b', 'c', 'd', 'e']

async function openBoards() {
  const c = fakeClient(makeState('done', { base_url: BASE }))
  await renderApp(c)
  fireEvent.click(screen.getAllByRole('button', { name: T('ui.guide.boards_title') })[0])
  await screen.findByRole('heading', { level: 1, name: T('ui.guide.boards_title') })
}

describe('the Dashboard ideas page', () => {
  it('shows the five boards, each a named picture with the board inside the hidden part, and says the data is made up', async () => {
    await openBoards()
    for (const id of IDS) {
      const board = screen.getByRole('img', { name: T(`ui.guide.board.${id}.label`) })
      expect(board.querySelector('[aria-hidden="true"] .bd-board')).toBeTruthy()
      expect(board.querySelector('a, button, input, [tabindex]')).toBeNull()
      expect(screen.getByRole('heading', { level: 2, name: T(`ui.guide.board.${id}.caption`) })).toBeTruthy()
    }
    expect(screen.getAllByRole('img')).toHaveLength(5)
    expect(screen.getByText(T('ui.guide.boards_intro'))).toBeTruthy()
  })

  it('the floor plan has its six rooms, six doors, windows and the furniture', async () => {
    await openBoards()
    const plan = screen.getByRole('img', { name: T('ui.guide.board.c.label') })
    for (const k of ['living', 'kitchen', 'bedroom', 'office']) expect(plan.textContent).toContain(T(`ui.boards.room.${k}`))
    for (const k of ['bath', 'hall']) expect(plan.textContent).toContain(T(`ui.boards.c.${k}`))
    const group = (stroke: string) => Array.from(plan.querySelectorAll(`svg g[stroke="${stroke}"]`))
    expect(group('#7b8696')[0].querySelectorAll('path')).toHaveLength(6) // six door leaves
    expect(group('#56606f')[0].querySelectorAll('path, rect')).toHaveLength(7) // the outer wall and the inner walls
    expect(group('#57e0d0')[0].querySelector('path')?.getAttribute('d')).toContain('M70 20H190') // windows
    const furniture = plan.querySelector('svg g[fill="#333b47"]') as Element
    expect(furniture.children).toHaveLength(37)
  })

  it('opens a board large in a dialog; Escape closes it and focus returns to the board', async () => {
    await openBoards()
    const opener = screen.getByRole('button', { name: T('ui.guide.board_open', { name: T('ui.guide.board.c.caption') }) })
    // no opener.focus(): a click does not always focus a button (Firefox, WKWebView)
    expect(document.activeElement).not.toBe(opener)
    fireEvent.click(opener)
    const dialog = await screen.findByRole('dialog')
    expect(within(dialog).getByRole('img', { name: T('ui.guide.board.c.label') })).toBeTruthy()
    expect(document.activeElement?.id).toBe('board-dialog-title')
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(document.activeElement).toBe(opener)
    fireEvent.click(opener)
    fireEvent.click(within(await screen.findByRole('dialog')).getByRole('button', { name: T('ui.guide.board_close_label') }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('while a board is open the rest of the window is inert (a screen reader cannot leave the dialog), and it is live again after', async () => {
    await openBoards()
    const app = document.querySelector('.app') as HTMLElement
    expect(app.hasAttribute('inert')).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: T('ui.guide.board_open', { name: T('ui.guide.board.c.caption') }) }))
    const dialog = await screen.findByRole('dialog')
    expect(app.hasAttribute('inert')).toBe(true)
    expect(app.contains(dialog)).toBe(false)
    fireEvent.keyDown(document, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
    expect(app.hasAttribute('inert')).toBe(false)
  })

  it('the board is a named picture on the page, outside any button, and the opener is a real button beside it', async () => {
    await openBoards()
    const section = document.querySelector('.step.guide') as HTMLElement
    for (const id of IDS) {
      const pic = screen.getByRole('img', { name: T(`ui.guide.board.${id}.label`) })
      expect(pic.closest('button, [role="button"]')).toBeNull()
      const opener = screen.getByRole('button', { name: T('ui.guide.board_open', { name: T(`ui.guide.board.${id}.caption`) }) })
      expect(opener.contains(pic)).toBe(false)
      expect(opener.parentElement).toBe(pic.parentElement)
    }
    expect(section.querySelector('button div, button section, button svg:not([aria-hidden="true"])')).toBeNull()
  })

  it('a click on the picture itself opens it large, and Close does not reopen it', async () => {
    await openBoards()
    fireEvent.click(screen.getByRole('img', { name: T('ui.guide.board.a.label') }))
    const dialog = await screen.findByRole('dialog')
    fireEvent.click(within(dialog).getByRole('button', { name: T('ui.guide.board_close_label') }))
    expect(screen.queryByRole('dialog')).toBeNull()
  })

  it('Tab stays inside the dialog, forwards and backwards', async () => {
    await openBoards()
    fireEvent.click(screen.getByRole('button', { name: T('ui.guide.board_open', { name: T('ui.guide.board.b.caption') }) }))
    const dialog = await screen.findByRole('dialog')
    const close = within(dialog).getByRole('button', { name: T('ui.guide.board_close_label') })
    const title = dialog.querySelector('#board-dialog-title') as HTMLElement
    expect(document.activeElement).toBe(title)
    // the Close button is the only stop inside: Tab from it goes round to itself, Shift+Tab from the title too
    close.focus()
    expect(fireEvent.keyDown(document, { key: 'Tab' })).toBe(false)
    expect(document.activeElement).toBe(close)
    title.focus()
    expect(fireEvent.keyDown(document, { key: 'Tab', shiftKey: true })).toBe(false)
    expect(document.activeElement).toBe(close)
    // focus that escaped to the page is pulled back in
    ;(document.querySelector('.btn.ghost') as HTMLElement).focus()
    expect(fireEvent.keyDown(document, { key: 'Tab' })).toBe(false)
    expect(dialog.contains(document.activeElement)).toBe(true)
  })

  it('the floor plan has unique ids while the page and the dialog both show it', async () => {
    await openBoards()
    fireEvent.click(screen.getByRole('button', { name: T('ui.guide.board_open', { name: T('ui.guide.board.c.caption') }) }))
    await screen.findByRole('dialog')
    const ids = Array.from(document.querySelectorAll('[id]')).map((e) => e.id)
    expect(ids.length).toBeGreaterThan(8)
    expect(ids.filter((x, i) => ids.indexOf(x) !== i)).toEqual([])
    for (const el of document.querySelectorAll('[fill^="url(#"]')) {
      const ref = /url\(#([^)]+)\)/.exec(el.getAttribute('fill') as string)![1]
      expect(document.getElementById(ref)).toBeTruthy()
    }
  })

  it('each Copy gives the board\'s sentence', async () => {
    const write = vi.fn(async () => undefined)
    Object.assign(navigator, { clipboard: { writeText: write } })
    await openBoards()
    for (const id of IDS) {
      const sentence = T(`ui.guide.board.${id}.ask`)
      fireEvent.click(screen.getByRole('button', { name: T('ui.guide.copy_for', { idea: sentence }) }))
      await waitFor(() => expect(write).toHaveBeenLastCalledWith(sentence))
    }
    expect(screen.getByText(T('ui.guide.copied'))).toBeTruthy()
  })

  it('makes no network request and holds nothing that loads from outside', async () => {
    const spy = vi.spyOn(globalThis, 'fetch')
    const before = spy.mock.calls.length
    await openBoards()
    fireEvent.click(screen.getAllByRole('button', { name: /^Open large/ })[0])
    await screen.findByRole('dialog')
    const section = document.querySelector('.step.guide') as HTMLElement
    expect(section.querySelector('img, image, link, script, iframe, video, audio, use[href]')).toBeNull()
    // everything shown except the origin link in the rail and the narrow footer (the program's own address)
    const shown = document.body.cloneNode(true) as HTMLElement
    shown.querySelectorAll('.side-origin').forEach((n) => n.remove())
    expect(shown.innerHTML).not.toMatch(/https?:\/\/|url\(\s*["']?(?!#)/)
    expect(spy.mock.calls.length).toBe(before)
    spy.mockRestore()
  })
})
