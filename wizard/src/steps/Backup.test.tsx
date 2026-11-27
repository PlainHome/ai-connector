import { act, cleanup, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import { fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const next = () => screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement

describe('Safety backup', () => {
  it('starts on a click, follows live events, and allows continuing when done', async () => {
    const c = fakeClient(makeState('backup'))
    await renderApp(c)
    expect(next().disabled).toBe(true)
    const start = (await screen.findByRole('button', { name: T('ui.backup.start') })) as HTMLButtonElement
    await waitFor(() => expect(start.disabled).toBe(false))
    fireEvent.click(start)
    await waitFor(() => expect(c.backupStart).toHaveBeenCalled())
    act(() => c.emit.backup({ state: 'running', stage: 'test.engine.stage.home' } as never))
    expect(await screen.findByText(T('test.engine.stage.home'))).toBeTruthy()
    expect(next().disabled).toBe(true)
    c.engine.setStep('backup', 'done')
    act(() => c.emit.backup({ state: 'done', name: 'safety 1' } as never))
    expect(await screen.findByText(T('ui.backup.done'))).toBeTruthy()
    expect(next().disabled).toBe(false)
  })

  it('reads the status on load', async () => {
    const c = fakeClient(makeState('backup'))
    c.backupStatus.mockResolvedValue({ state: 'done', name: 'x' })
    await renderApp(c)
    expect(await screen.findByText(T('ui.backup.done'))).toBeTruthy()
  })

  it('shows a failed backup with the engine reason and a retry', async () => {
    const c = fakeClient(makeState('backup'))
    c.backupStatus.mockResolvedValue({ state: 'failed', error: 'test.engine.backup_failed' })
    await renderApp(c)
    expect(await screen.findByText(T('test.engine.backup_failed'))).toBeTruthy()
    expect(screen.getByRole('button', { name: T('ui.common.retry') })).toBeTruthy()
    expect(next().disabled).toBe(true)
  })

  it('shows a start error', async () => {
    const c = fakeClient(makeState('backup'))
    c.backupStart.mockRejectedValue(new ApiError(409, 'test.engine.error.unreachable'))
    await renderApp(c)
    const start = (await screen.findByRole('button', { name: T('ui.backup.start') })) as HTMLButtonElement
    await waitFor(() => expect(start.disabled).toBe(false))
    fireEvent.click(start)
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
  })

  // Found by the end-to-end run: when Home Assistant refuses the backup at once,
  // the "failed" event arrives before the start call's own answer ("running").
  // The late answer must not hide the failure behind a spinner that never ends.
  it('keeps a result that arrived by event before the start call answered', async () => {
    const c = fakeClient(makeState('backup'))
    let answer: (v: unknown) => void = () => undefined
    c.backupStart.mockImplementation(() => new Promise((r) => { answer = r }) as never)
    await renderApp(c)
    const start = (await screen.findByRole('button', { name: T('ui.backup.start') })) as HTMLButtonElement
    await waitFor(() => expect(start.disabled).toBe(false))
    fireEvent.click(start)
    await waitFor(() => expect(c.backupStart).toHaveBeenCalled())
    act(() => c.emit.backup({ state: 'failed', error: 'test.engine.backup_failed' } as never))
    await act(async () => answer({ state: 'running', stage: 'test.engine.stage.home' }))
    expect(await screen.findByText(T('test.engine.backup_failed'))).toBeTruthy()
    expect(screen.queryByText(T('ui.backup.running'))).toBeNull()
  })

  it('a done stage the UI knows shows only its detail, so "ready" is said once', async () => {
    for (const stage of ['done_unencrypted', 'done_automatic', 'done_unencrypted_key_unused']) {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue({ state: 'done', name: 'x', stage: `engine.stage.${stage}` })
      const { unmount } = await renderApp(c)
      await screen.findByText(T('ui.backup.done'))
      openFolds()
      expect(await screen.findByText(T(`ui.backup.done_detail.${stage}`))).toBeTruthy()
      unmount()
    }
  })

  describe('a copy on this computer', () => {
    const idle = { state: 'done', name: 'x', backup_id: 'b1', stage: 'engine.stage.done_unencrypted', size: 123_400_000, copy: { state: 'idle', folder: '/home/anne/Downloads' } }
    const btn = () => screen.getByRole('button', { name: T('ui.backup.copy.button', { size: '123.4 MB' }) }) as HTMLButtonElement

    it('says why, where, how big and what it holds BEFORE the button, and the plain-words encryption case', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue(idle)
      await renderApp(c)
      await screen.findByText(T('ui.backup.copy.heading'))
      openFolds()
      expect(screen.getByText(T('ui.backup.copy.why'))).toBeTruthy()
      const block = document.querySelector('.copy-block') as HTMLElement
      const text = block.textContent ?? ''
      const order = [
        T('ui.backup.copy.why'),
        T('ui.backup.copy.where', { folder: '/home/anne/Downloads' }),
        T('ui.backup.copy.size', { size: '123.4 MB' }),
        T('ui.backup.copy.contents'),
        T('ui.backup.copy.plain'),
        T('ui.backup.copy.button', { size: '123.4 MB' }),
      ].map((x) => text.indexOf(x))
      expect(order.every((i) => i >= 0)).toBe(true)
      expect([...order].sort((a, b) => a - b)).toEqual(order) // the button comes last
      expect(text).toContain('anyone who gets this file can read it'.replace('anyone', 'Anyone'))
      expect(within(block).queryByText(T('ui.backup.copy.encrypted'))).toBeNull()
      expect(T('ui.backup.copy.contents')).toContain('passwords and other secrets')
      expect(T('ui.backup.copy.why')).toContain('same disk')
      expect(within(block).getByText(T('ui.backup.copy.optional'))).toBeTruthy()
    })

    it('an encrypted backup says it needs the key from the emergency kit and that the program has none', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue({ ...idle, encrypted: true })
      await renderApp(c)
      expect(await screen.findByText(T('ui.backup.copy.encrypted'))).toBeTruthy()
      expect(screen.queryByText(T('ui.backup.copy.plain'))).toBeNull()
      expect(T('ui.backup.copy.encrypted')).toContain('this program does not have that key'.replace('this', 'This'))
    })

    it('it is optional: Continue works without it', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue(idle)
      c.engine.setStep('backup', 'done')
      await renderApp(c)
      await screen.findByText(T('ui.backup.copy.heading'))
      expect(next().disabled).toBe(false)
      expect(c.backupCopy).not.toHaveBeenCalled() // never automatic
    })

    it('starts on a click, shows progress from events, then the full path with a copy button and the Undo line', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue(idle)
      c.backupCopy.mockResolvedValue({ ...idle, copy: { state: 'running', folder: '/home/anne/Downloads', done: 0, total: 123_400_000 } })
      const writeText = vi.fn(async () => undefined)
      Object.assign(navigator, { clipboard: { writeText } })
      await renderApp(c)
      await screen.findByText(T('ui.backup.copy.heading'))
      fireEvent.click(btn())
      await waitFor(() => expect(c.backupCopy).toHaveBeenCalledTimes(1))
      expect(await screen.findByText(T('ui.backup.copy.running', { done: '0 byte', total: '123.4 MB' }))).toBeTruthy()
      act(() => c.emit.backup({ ...idle, copy: { state: 'running', folder: '/home/anne/Downloads', done: 61_700_000, total: 123_400_000 } } as never))
      expect(await screen.findByText(T('ui.backup.copy.running', { done: '61.7 MB', total: '123.4 MB' }))).toBeTruthy()
      const bar = document.querySelector('progress') as HTMLProgressElement
      expect(bar.value).toBe(61_700_000)
      expect(bar.max).toBe(123_400_000)
      const path = '/home/anne/Downloads/home-assistant-safety-backup-2026-11-22.tar'
      act(() => c.emit.backup({ ...idle, copy: { state: 'done', folder: '/home/anne/Downloads', done: 123_400_000, total: 123_400_000, path } } as never))
      expect(await screen.findByText(T('ui.backup.copy.done'))).toBeTruthy()
      expect(screen.getByText(path)).toBeTruthy()
      expect(screen.getByText(T('ui.backup.copy.undo_note'))).toBeTruthy()
      fireEvent.click(screen.getByRole('button', { name: T('ui.backup.copy.copy_path') }))
      await waitFor(() => expect(writeText).toHaveBeenCalledWith(path))
      expect(await screen.findByText(T('ui.backup.copy.copied'))).toBeTruthy()
    })

    it('a result that arrived by event before the start answered is not overwritten', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue(idle)
      let answer: (v: unknown) => void = () => undefined
      c.backupCopy.mockImplementation(() => new Promise((r) => { answer = r }) as never)
      await renderApp(c)
      await screen.findByText(T('ui.backup.copy.heading'))
      fireEvent.click(btn())
      await waitFor(() => expect(c.backupCopy).toHaveBeenCalled())
      act(() => c.emit.backup({ ...idle, copy: { state: 'done', folder: '/d', path: '/d/x.tar' } } as never))
      await act(async () => answer({ ...idle, copy: { state: 'running', folder: '/d' } }))
      expect(await screen.findByText(T('ui.backup.copy.done'))).toBeTruthy()
      expect(document.querySelector('progress')).toBeNull()
    })

    it('a failed copy says why (numbers included) and offers the button again', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue({ ...idle, copy: { state: 'failed', folder: '/d', error: 'test.engine.copy_no_space', params: { need: '2 GB', free: '1 GB' } } })
      await renderApp(c)
      expect(await screen.findByText(T('ui.backup.copy.failed'))).toBeTruthy()
      expect(screen.getByText(T('ui.backup.copy.failed_next'))).toBeTruthy()
      expect(btn().disabled).toBe(false)
    })

    it('a copy already made is shown as done with its path (after a restart)', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue({ ...idle, copy: { state: 'done', folder: '/d', path: '/d/home-assistant-safety-backup-2026-11-22.tar' } })
      await renderApp(c)
      expect(await screen.findByText('/d/home-assistant-safety-backup-2026-11-22.tar')).toBeTruthy()
      expect(screen.queryByRole('button', { name: new RegExp(T('ui.backup.copy.button_nosize')) })).toBeNull()
    })

    it('without a size the button still works, and no copy block appears before the backup is done', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue({ state: 'idle' })
      await renderApp(c)
      await screen.findByRole('button', { name: T('ui.backup.start') })
      expect(document.querySelector('.copy-block')).toBeNull()
      const c2 = fakeClient(makeState('backup'))
      c2.backupStatus.mockResolvedValue({ state: 'done', copy: { state: 'idle', folder: '/d' } })
      cleanup()
      await renderApp(c2)
      expect(await screen.findByRole('button', { name: T('ui.backup.copy.button_nosize') })).toBeTruthy()
      expect(screen.queryByText(new RegExp(T('ui.backup.copy.size', { size: '' }).slice(0, 12)))).toBeNull()
    })
  })

  describe('an encrypted backup carries the warning about the key', () => {
    const enc = { state: 'done', name: 'x', backup_id: 'b1', stage: 'engine.stage.done_automatic', size: 5_000_000, encrypted: true, copy: { state: 'idle', folder: '/d' } }

    it('the warning stands under "ready", before the link and before the copy block, and does not lock Continue', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue(enc)
      c.engine.setStep('backup', 'done')
      await renderApp(c)
      const heading = await screen.findByRole('heading', { name: T('ui.kitwarn.heading') })
      const block = heading.closest('section') as HTMLElement
      expect(block.textContent).toContain(T('ui.kitwarn.body'))
      expect(within(block).getByRole('link', { name: new RegExp(T('ui.backups.kit_link')) })).toBeTruthy()
      expect(within(block).getByLabelText(T('ui.backups.kit_file_label'))).toBeTruthy()
      expect(within(block).getByLabelText(T('ui.backups.kit_last4_label'))).toBeTruthy()
      // order in the page: ready, warning, link to the list, copy block
      const html = document.querySelector('.step-body')!.innerHTML
      const at = (x: string) => html.indexOf(x)
      const order = [T('ui.backup.done'), T('ui.kitwarn.heading'), T('ui.backup.see_link'), T('ui.backup.copy.heading')].map(at)
      expect(order.every((i) => i >= 0)).toBe(true)
      expect([...order].sort((a, b) => a - b)).toEqual(order)
      // the link says to remember the kit (behind Details)
      openFolds()
      expect(screen.getByText(T('ui.backup.see_desc_encrypted'))).toBeTruthy()
      expect(T('ui.backup.see_desc_encrypted')).toContain('Remember: to open a backup you need the emergency kit.')
      // the copy block says it first
      expect(screen.getByText(T('ui.backup.copy.kit_first'))).toBeTruthy()
      expect(T('ui.backup.copy.encrypted')).toBeTruthy()
      expect(next().disabled).toBe(false)
    })

    it('a right proof turns the warning into the green confirmation and the copy block stops warning', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue(enc)
      await renderApp(c)
      fireEvent.change(await screen.findByLabelText(T('ui.backups.kit_last4_label')), { target: { value: '2345' } })
      fireEvent.click(screen.getByRole('button', { name: T('ui.backups.kit_last4_button') }))
      expect(await screen.findByText(T('ui.backups.kit_ok'))).toBeTruthy()
      expect(c.kitVerify).toHaveBeenCalledWith({ last4: '2345' })
      expect(screen.queryByText(T('ui.kitwarn.heading'))).toBeNull()
      expect(screen.queryByText(T('ui.backup.copy.kit_first'))).toBeNull()
    })

    it('proven earlier (in any step): the confirmation, no question', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue({ ...enc, kit_proven: true })
      await renderApp(c)
      expect(await screen.findByText(T('ui.backups.kit_ok'))).toBeTruthy()
      expect(screen.queryByLabelText(T('ui.backups.kit_file_label'))).toBeNull()
      expect(screen.queryByText(T('ui.kitwarn.heading'))).toBeNull()
    })

    it('not encrypted: no warning, the old text on the link', async () => {
      const c = fakeClient(makeState('backup'))
      c.backupStatus.mockResolvedValue({ ...enc, encrypted: false, stage: 'engine.stage.done_unencrypted' })
      await renderApp(c)
      await screen.findByText(T('ui.backup.done'))
      openFolds()
      expect(await screen.findByText(T('ui.backup.see_desc'))).toBeTruthy()
      expect(screen.queryByText(T('ui.kitwarn.heading'))).toBeNull()
      expect(screen.queryByText(T('ui.backup.copy.kit_first'))).toBeNull()
    })
  })
})
