// The fake goto refuses like the engine: 'done' is reachable only when the
// backups step is done or skipped, which only backupsApply can make it.
import { fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { BackupsApplyRequest, BackupsView } from '../api/types.ts'
import { fakeClient, LINKS, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

const off: BackupsView = { automatic: false, existing: false, agents: [{ id: 'backup.local', name: 'This system', selected: true }], emergency_kit_needed: false, locations: [] }
const on: BackupsView = { ...off, automatic: true, existing: true, schedule: 'daily', emergency_kit_needed: true }
const next = () => screen.getByRole('button', { name: new RegExp(`^(${T('ui.common.next')}|${T('ui.backups.skip')})$`) }) as HTMLButtonElement

async function proveWithLast4(chars: string) {
  fireEvent.change(await screen.findByLabelText(T('ui.backups.kit_last4_label')), { target: { value: chars } })
  fireEvent.click(screen.getByRole('button', { name: T('ui.backups.kit_last4_button') }))
  await screen.findByText(T('ui.backups.kit_ok'))
}

/** A client whose backupsApply moves the step the way the engine does. */
function engineLike(initial: BackupsView) {
  const c = fakeClient(makeState('backups'), {}, { strict: true })
  let view = initial
  let proven = false
  // The engine says yes to the right last four characters, or to a kit text holding GOODKEY.
  c.kitVerify.mockImplementation(async (req: { file?: string; last4?: string }) => {
    const ok = req.last4 === '2345' || (req.file ?? '').split(/\s+/).includes('GOODKEY')
    if (ok) proven = true
    return { ok }
  })
  c.getBackups.mockImplementation(async () => view)
  c.backupsApply.mockImplementation(async (req: BackupsApplyRequest) => {
    if (!req.automatic) {
      c.engine.setStep('backups', 'skipped')
      return view
    }
    if (!view.automatic) view = { ...on }
    if (proven) view = { ...view, emergency_kit_needed: false }
    c.engine.setStep('backups', view.emergency_kit_needed ? 'active' : 'done')
    return view
  })
  return c
}

describe('Backups', () => {
  it('announces what will be set, turns backups on with a click, then gates on the emergency kit', async () => {
    const c = engineLike(off)
    await renderApp(c)
    expect(await screen.findByText(T('ui.backups.will.daily'))).toBeTruthy()
    expect(screen.getByText(T('ui.backups.will.encrypt_short'))).toBeTruthy()
    openFolds()
    expect(screen.getByText(T('ui.backups.will.encrypt'))).toBeTruthy()
    expect(screen.getByText(T('ui.backups.will.copies', { copies: T('ui.backups.copy_local') }))).toBeTruthy()
    expect(screen.getByText(T('ui.backups.will.keep.other', { copies: 3 }))).toBeTruthy()
    expect(c.backupsApply).not.toHaveBeenCalled()
    // Before Turn on, Next is the honest skip.
    expect(next().textContent).toBe(T('ui.backups.skip'))
    expect(next().disabled).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: T('ui.backups.turn_on') }))
    await waitFor(() => expect(c.backupsApply).toHaveBeenCalledWith({ automatic: true, agents: ['backup.local'] }))

    expect(await screen.findByText(T('ui.backups.kit_warning'))).toBeTruthy()
    // the kit is on the Backup page of Home Assistant (the key card is not on the settings page)
    expect(screen.getByRole('link', { name: new RegExp(T('ui.backups.kit_link')) }).getAttribute('href')).toBe(LINKS.backup_overview)
    // there is no "I have saved it" tick; the only checkbox is the deliberate way out
    expect(screen.getAllByRole('checkbox').map((c) => c.closest('label')?.textContent)).toEqual([T('ui.backups.kit_waive')])
    expect(next().disabled).toBe(true)
    await proveWithLast4('2345')
    expect(next().disabled).toBe(false)
    fireEvent.click(next())
    await waitFor(() => expect(c.backupsApply).toHaveBeenLastCalledWith({ automatic: true, agents: ['backup.local'] }))
    expect((await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') }))).toBeTruthy()
  })

  it('not pressing Turn on: Next skips the step and records automatic: false', async () => {
    const c = engineLike(off)
    await renderApp(c)
    await screen.findByRole('button', { name: T('ui.backups.turn_on') })
    fireEvent.click(next())
    await waitFor(() => expect(c.backupsApply).toHaveBeenCalledWith({ automatic: false, agents: [] }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') })).toBeTruthy()
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('existing settings: says nothing will change, and Continue still records the step', async () => {
    const c = engineLike({ ...on, emergency_kit_needed: false, agents: [{ id: 'backup.local', name: 'This system', selected: true }, { id: 'nas.1', name: 'NAS', selected: true }] })
    await renderApp(c)
    expect(await screen.findByText(T('ui.backups.existing'))).toBeTruthy()
    expect(screen.getByText(T('ui.backups.existing_note'))).toBeTruthy()
    fireEvent.click(next())
    await waitFor(() => expect(c.backupsApply).toHaveBeenCalledWith({ automatic: true, agents: ['backup.local', 'nas.1'] }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') })).toBeTruthy()
  })

  describe('where the copies are kept', () => {
    const local = { id: 'hassio.local', name: 'This system', kind: 'local' as const, available: true }
    const existing = (locations: BackupsView['locations'], where: BackupsView['where']): BackupsView => ({ ...on, emergency_kit_needed: false, locations, where })

    it('only on Home Assistant itself: a warning in plain words, the off-site choices as links, and the list read again on request', async () => {
      const c = engineLike(existing([local], 'local_only'))
      await renderApp(c)
      expect(await screen.findByText(T('ui.backups.place.local'))).toBeTruthy()
      expect(screen.getByRole('alert').textContent).toContain(T('ui.backups.only_local'))
      expect(screen.getByText(T('ui.backups.other_apps_note'))).toBeTruthy()
      for (const [id, link] of [['onedrive', LINKS.add_onedrive], ['google_drive', LINKS.add_google_drive]]) {
        expect(screen.getByRole('link', { name: new RegExp(T(`ui.backups.provider.${id}.link`)) }).getAttribute('href')).toBe(link)
      }
      // nothing in the settings is changed from here: no Turn on, no choice boxes
      expect(screen.queryByRole('button', { name: T('ui.backups.turn_on') })).toBeNull()
      expect(screen.queryByRole('checkbox')).toBeNull()
      const reads = c.getBackups.mock.calls.length
      fireEvent.click(within(screen.getByRole('alert')).getByRole('button', { name: T('ui.common.check_again') }))
      await waitFor(() => expect(c.getBackups.mock.calls.length).toBe(reads + 1))
      expect(c.backupsApply).not.toHaveBeenCalled()
    })

    it('a place outside Home Assistant: a calm confirmation that names it, and no warning', async () => {
      const c = engineLike(existing([local, { id: 'nas.1', name: 'Family NAS', kind: 'network', available: true }, { id: 'google_drive.1', name: 'Google Drive (a)', kind: 'google_drive', available: true }], 'outside'))
      await renderApp(c)
      expect(await screen.findByText(T('ui.backups.place.network', { name: 'Family NAS' }))).toBeTruthy()
      expect(screen.queryByRole('alert')).toBeNull()
      expect(screen.getByText(T('ui.backups.kept_elsewhere', { places: `Family NAS, ${T('ui.backups.place.google_drive')}` }))).toBeTruthy()
    })

    it('a place that is ticked but not reachable is no place outside: it is shown as set up but not reachable, inside the warning', async () => {
      const cloud = { id: 'cloud.cloud', name: 'cloud.cloud', kind: 'cloud' as const, available: false }
      const c = engineLike(existing([local, cloud], 'local_only'))
      await renderApp(c)
      expect(await screen.findByText(T('ui.backups.place.cloud'))).toBeTruthy()
      expect(screen.getByText(T('ui.backups.place.unreachable'))).toBeTruthy()
      const alert = screen.getByRole('alert')
      expect(alert.textContent).toContain(T('ui.backups.only_local'))
      expect(alert.textContent).toContain(T('ui.backups.unreachable_warn', { places: T('ui.backups.place.cloud') }))
      expect(screen.queryByText(/kept_elsewhere/)).toBeNull()
      expect(screen.queryByText(T('ui.backups.kept_elsewhere', { places: T('ui.backups.place.cloud') }))).toBeNull()
    })

    it('no automatic backups: no list and no warning', async () => {
      await renderApp(engineLike({ ...off, existing: true, automatic: false }))
      await screen.findByText(T('ui.backups.existing_off'))
      expect(screen.queryByText(T('ui.backups.places_heading'))).toBeNull()
    })

    it('where this program sets backups up the list is there too, with the warning when nothing is outside, and the kit warning stays', async () => {
      const c = engineLike(off)
      c.backupsApply.mockImplementation(async () => {
        c.engine.setStep('backups', 'active')
        return { ...on, existing: false, locations: [local], where: 'local_only' as const }
      })
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.backups.turn_on') }))
      await screen.findByText(T('ui.backups.turned_on'))
      expect(screen.getByRole('alert').textContent).toContain(T('ui.backups.only_local'))
      // the loud kit warning and the check stay
      expect(screen.getByText(T('ui.backups.kit_warning'))).toBeTruthy()
    })
  })

  it('existing settings without automatic backups: says so, leaves them alone, never claims backups are on', async () => {
    const c = engineLike({ ...off, existing: true, automatic: false })
    await renderApp(c)
    expect(await screen.findByText(T('ui.backups.existing_off'))).toBeTruthy()
    expect(screen.getByText(T('ui.backups.existing_note'))).toBeTruthy()
    expect(screen.queryByText(T('ui.backups.existing'))).toBeNull()
    expect(screen.queryByText(T('ui.backups.turned_on'))).toBeNull()
    expect(screen.queryByRole('button', { name: T('ui.backups.turn_on') })).toBeNull()
    expect(screen.getByRole('link', { name: new RegExp(T('ui.backups.settings_link')) }).getAttribute('href')).toBe(LINKS.backup_settings)
    fireEvent.click(next())
    await waitFor(() => expect(c.backupsApply).toHaveBeenCalledWith({ automatic: false, agents: ['backup.local'] }))
    expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') })).toBeTruthy()
  })

  it('existing settings without automatic backups and a pending kit: Continue never turns backups on', async () => {
    const c = engineLike({ ...off, existing: true, automatic: false, emergency_kit_needed: true })
    await renderApp(c)
    await screen.findByText(T('ui.backups.kit_warning'))
    await proveWithLast4('2345')
    fireEvent.click(next())
    await waitFor(() => expect(c.backupsApply).toHaveBeenCalled())
    expect(c.backupsApply.mock.calls[0][0]).toEqual({ automatic: false, agents: ['backup.local'] })
  })

  it('every combination of automatic / existing / kit renders something true and can be finished', async () => {
    for (const automatic of [false, true]) {
      for (const existing of [false, true]) {
        for (const kit of [false, true]) {
          const label = `automatic=${automatic} existing=${existing} kit=${kit}`
          const c = engineLike({ ...off, automatic, existing, emergency_kit_needed: kit, schedule: automatic ? 'daily' : undefined })
          const { unmount } = await renderApp(c)
          await waitFor(() => expect(document.querySelector('.step-body')?.textContent?.length, label).toBeGreaterThan(0))
          const body = document.querySelector('.step-body') as HTMLElement
          if (existing) {
            expect(within(body).getByText(T(automatic ? 'ui.backups.existing' : 'ui.backups.existing_off')), label).toBeTruthy()
            expect(within(body).queryByRole('button', { name: T('ui.backups.turn_on') }), label).toBeNull()
          } else if (!automatic) {
            expect(within(body).getByRole('button', { name: T('ui.backups.turn_on') }), label).toBeTruthy()
          } else {
            expect(within(body).getByText(T('ui.backups.turned_on')), label).toBeTruthy()
          }
          // Never claim backups are on unless they are.
          if (!automatic) expect(within(body).queryByText(T('ui.backups.turned_on')), label).toBeNull()
          const kitRequired = kit && automatic
          expect(next().disabled, label).toBe(kitRequired)
          if (kitRequired) {
            expect(screen.getByText(T('ui.backups.hint_kit')), label).toBeTruthy()
            await proveWithLast4('2345')
          }
          fireEvent.click(next())
          await waitFor(() => expect(c.backupsApply, label).toHaveBeenCalled())
          const sent = c.backupsApply.mock.calls.at(-1)![0]
          expect(sent.automatic, label).toBe(automatic)
          expect('kit_saved' in sent, label).toBe(false)
          expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') }), label).toBeTruthy()
          unmount()
        }
      }
    }
  })

  it('an off-site provider links into Home Assistant and "check again" re-reads the backups', async () => {
    const c = engineLike(off)
    c.getBackups
      .mockResolvedValueOnce(off)
      .mockResolvedValueOnce({ ...off, agents: [...off.agents, { id: 'onedrive.e1', name: 'OneDrive Sam', selected: false }] })
    await renderApp(c)
    fireEvent.click(await screen.findByLabelText(new RegExp(T('ui.backups.provider.onedrive'))))
    const link = screen.getByRole('link', { name: new RegExp(T('ui.backups.provider.onedrive.link')) })
    expect(link.getAttribute('href')).toBe(LINKS.add_onedrive)
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
    expect((screen.getByRole('button', { name: T('ui.backups.turn_on') }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.check_again') }))
    expect(await screen.findByText(T('ui.backups.provider_found', { name: 'OneDrive Sam' }))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.backups.turn_on') }))
    await waitFor(() => expect(c.backupsApply).toHaveBeenCalledWith({ automatic: true, agents: ['backup.local', 'onedrive.e1'] }))
  })

  it("mentions that Google Drive needs more steps on Google's side", async () => {
    await renderApp(engineLike(off))
    expect(await screen.findByText(T('ui.backups.provider.google_drive.about'))).toBeTruthy()
  })

  it('shows an apply error and stays', async () => {
    const c = engineLike(off)
    c.backupsApply.mockRejectedValue(new ApiError(502, 'test.engine.error.unreachable'))
    await renderApp(c)
    fireEvent.click(await screen.findByRole('button', { name: T('ui.backups.turn_on') }))
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(T('step.backups.title'))
    expect(screen.getByRole('button', { name: T('ui.backups.turn_on') })).toBeTruthy()
  })

  it('if the engine refuses to move on anyway, its error is shown and the page stays', async () => {
    const c = engineLike(off)
    // The apply answers, but the engine does not count the step as finished.
    c.backupsApply.mockResolvedValue(off)
    await renderApp(c)
    await screen.findByRole('button', { name: T('ui.backups.turn_on') })
    fireEvent.click(next())
    expect(await screen.findByText(T('test.engine.error.not_reachable'))).toBeTruthy()
    expect(screen.getByRole('heading', { level: 1 }).textContent).toBe(T('step.backups.title'))
  })

  describe('the emergency kit is proven, not ticked', () => {
    const turnedOn = async (c = engineLike(off)) => {
      await renderApp(c)
      fireEvent.click(await screen.findByRole('button', { name: T('ui.backups.turn_on') }))
      await screen.findByText(T('ui.backups.kit_warning'))
      return c
    }
    const choose = async (file: File) => {
      const input = (await screen.findByLabelText(T('ui.backups.kit_file_label'))) as HTMLInputElement
      fireEvent.change(input, { target: { files: [file] } })
    }

    it('is the most visible block: a bordered warning that starts with the one sentence and lists three numbered steps', async () => {
      await turnedOn()
      const block = document.querySelector('.kit-alert') as HTMLElement
      expect(block).toBeTruthy()
      expect(block.querySelector('.kit-first')?.textContent).toBe(T('ui.backups.kit_warning'))
      expect(T('ui.backups.kit_warning').startsWith('Without this file')).toBe(true)
      expect(T('ui.backups.kit_warning')).toContain('A backup you cannot open is not a backup.')
      const steps = block.querySelectorAll('ol.kit-steps > li')
      expect(steps.length).toBe(3)
      expect(within(block).getByText(T('ui.backups.kit_step1'))).toBeTruthy()
      expect(within(block).getByText(T('ui.backups.kit_step2'))).toBeTruthy()
      expect(within(block).getByText(T('ui.backups.kit_step3'))).toBeTruthy()
      expect(within(block).getByText(T('ui.backups.kit_file_note'))).toBeTruthy()
      // the link leaves the wizard in a new tab, like every other link
      expect(within(block).getByRole('link', { name: new RegExp(T('ui.backups.kit_link')) }).getAttribute('target')).toBe('_blank')
    })

    it('a kit file is read here, sent as text, and a right answer unlocks Continue', async () => {
      const c = await turnedOn()
      expect(next().disabled).toBe(true)
      expect(screen.getByText(T('ui.backups.hint_kit'))).toBeTruthy()
      const text = 'Encryption key:\nGOODKEY\n'
      await choose(new File([text], 'kit.txt', { type: 'text/plain' }))
      expect(await screen.findByText(T('ui.backups.kit_ok'))).toBeTruthy()
      expect(c.kitVerify).toHaveBeenCalledWith({ file: text })
      expect(next().disabled).toBe(false)
      // the answer is shown, the key never is
      expect(document.body.textContent).not.toContain('GOODKEY')
      fireEvent.click(next())
      await waitFor(() => expect(c.backupsApply).toHaveBeenLastCalledWith({ automatic: true, agents: ['backup.local'] }))
      expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') })).toBeTruthy()
    })

    it('a wrong file says so plainly, keeps Continue locked and lets the same file be chosen again', async () => {
      const c = await turnedOn()
      await choose(new File(['Encryption key:\nOTHER\n'], 'kit.txt', { type: 'text/plain' }))
      expect(await screen.findByText(T('ui.backups.kit_bad_file'))).toBeTruthy()
      expect(screen.getByRole('alert').textContent).toContain(T('ui.backups.kit_bad_file'))
      expect(next().disabled).toBe(true)
      expect(c.backupsApply).toHaveBeenCalledTimes(1) // only Turn on
      await choose(new File(['GOODKEY'], 'kit2.txt', { type: 'text/plain' }))
      expect(await screen.findByText(T('ui.backups.kit_ok'))).toBeTruthy()
      expect(screen.queryByText(T('ui.backups.kit_bad_file'))).toBeNull()
    })

    it('a file over 64 KB is refused here and never sent', async () => {
      const c = await turnedOn()
      await choose(new File(['x'.repeat(64 * 1024 + 1)], 'big.txt', { type: 'text/plain' }))
      expect(await screen.findByText(T('ui.backups.kit_file_too_big'))).toBeTruthy()
      expect(c.kitVerify).not.toHaveBeenCalled()
      expect(next().disabled).toBe(true)
    })

    it('a file whose JSON-escaped body would pass 64 KB is refused here, with the specific text', async () => {
      const c = await turnedOn()
      // 30000 quotes are 30 KB of file but 60 KB + of escaped text with the rest; 40000 are over
      await choose(new File(['"'.repeat(40000)], 'quotes.txt', { type: 'text/plain' }))
      expect(await screen.findByText(T('ui.backups.kit_file_too_big'))).toBeTruthy()
      expect(c.kitVerify).not.toHaveBeenCalled()
    })

    it('the same file can be chosen again after every kind of answer', async () => {
      await turnedOn()
      const input = (await screen.findByLabelText(T('ui.backups.kit_file_label'))) as HTMLInputElement
      for (const f of [new File(['x'.repeat(64 * 1024 + 1)], 'big.txt'), new File(['OTHER'], 'wrong.txt')]) {
        Object.defineProperty(input, 'value', { writable: true, value: 'C:\\fakepath\\' + f.name })
        fireEvent.change(input, { target: { files: [f] } })
        await waitFor(() => expect(input.value).toBe(''))
      }
    })

    it('the last four characters: wrong ones say so, right ones unlock; five characters cannot be typed', async () => {
      const c = await turnedOn()
      const input = (await screen.findByLabelText(T('ui.backups.kit_last4_label'))) as HTMLInputElement
      const button = screen.getByRole('button', { name: T('ui.backups.kit_last4_button') }) as HTMLButtonElement
      expect(input.maxLength).toBe(4)
      expect(button.disabled).toBe(true)
      fireEvent.change(input, { target: { value: '12' } })
      expect(button.disabled).toBe(true)
      fireEvent.change(input, { target: { value: '0000' } })
      fireEvent.click(button)
      expect(await screen.findByText(T('ui.backups.kit_bad_last4'))).toBeTruthy()
      expect(c.kitVerify).toHaveBeenCalledWith({ last4: '0000' })
      expect(next().disabled).toBe(true)
      fireEvent.change(input, { target: { value: '2345' } })
      fireEvent.submit(input.closest('form') as HTMLFormElement) // Enter in the field
      expect(await screen.findByText(T('ui.backups.kit_ok'))).toBeTruthy()
      expect(next().disabled).toBe(false)
    })

    it('an engine error (too many tries) is shown and nothing unlocks', async () => {
      const c = await turnedOn()
      c.kitVerify.mockRejectedValue(new ApiError(429, 'test.engine.error.unreachable'))
      fireEvent.change(await screen.findByLabelText(T('ui.backups.kit_last4_label')), { target: { value: '2345' } })
      fireEvent.click(screen.getByRole('button', { name: T('ui.backups.kit_last4_button') }))
      expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
      expect(next().disabled).toBe(true)
    })

    it('has real labels for the file and the characters, and the notes are tied to them', async () => {
      await turnedOn()
      const file = screen.getByLabelText(T('ui.backups.kit_file_label'))
      expect(file.getAttribute('type')).toBe('file')
      expect(file.getAttribute('aria-describedby')).toBeTruthy()
      const last4 = screen.getByLabelText(T('ui.backups.kit_last4_label'))
      expect(document.getElementById(last4.getAttribute('aria-describedby') as string)?.textContent).toBe(T('ui.backups.kit_last4_hint'))
    })
  })

  it('says what Home Assistant already has in the lead when settings exist, and names the kit steps in order', async () => {
    const c = engineLike(on)
    await renderApp(c)
    expect(await screen.findByText(T('ui.backups.lead_existing'))).toBeTruthy()
    expect(screen.queryByText(T('ui.backups.lead'))).toBeNull()
    const steps = Array.from(document.querySelectorAll('.kit-steps > li')).map((li) => li.textContent ?? '')
    expect(steps[0]).toContain(T('ui.backups.kit_step1'))
    expect(steps[1]).toContain(T('ui.backups.kit_step2'))
    expect(steps[1]).toContain(T('ui.backups.kit_last4_label'))
    expect(steps[2]).toContain(T('ui.backups.kit_step3'))
  })

  describe('encrypted backups that were already there', () => {
    const encrypted: BackupsView = { ...off, automatic: true, existing: true, schedule: 'daily', emergency_kit_needed: true, encrypted: true }
    const waiveBox = () => screen.getByLabelText(T('ui.backups.kit_waive')) as HTMLInputElement

    it('asks for the kit although the program leaves the settings alone; Continue stays locked until the proof', async () => {
      const c = engineLike(encrypted)
      await renderApp(c)
      expect(await screen.findByText(T('ui.backups.existing'))).toBeTruthy()
      expect(screen.getByText(T('ui.backups.kit_warning'))).toBeTruthy()
      expect(next().disabled).toBe(true)
      expect(screen.getByText(T('ui.backups.hint_kit'))).toBeTruthy()
      await proveWithLast4('2345')
      expect(next().disabled).toBe(false)
      expect(screen.getByText(T('ui.backups.kit_ok'))).toBe(screen.getByText('You have the right key for this Home Assistant.'))
      fireEvent.click(next())
      await waitFor(() => expect(c.backupsApply).toHaveBeenCalled())
      expect(c.kitWaive).not.toHaveBeenCalled()
      expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') })).toBeTruthy()
    })

    it('the deliberate way out: unticked Continue is locked; ticked, the engine is told before the step finishes', async () => {
      const c = engineLike(encrypted)
      await renderApp(c)
      await screen.findByText(T('ui.backups.kit_warning'))
      expect(waiveBox().checked).toBe(false)
      expect(next().disabled).toBe(true)
      fireEvent.click(waiveBox())
      expect(next().disabled).toBe(false)
      c.backupsApply.mockImplementationOnce(async () => {
        expect(c.kitWaive).toHaveBeenCalledWith({ understood: true }) // already recorded
        c.engine.setStep('backups', 'done')
        return { ...encrypted, emergency_kit_needed: false, kit_waived: true }
      })
      fireEvent.click(next())
      await waitFor(() => expect(c.backupsApply).toHaveBeenCalled())
      expect(await screen.findByRole('heading', { level: 1, name: T('ui.done.heading') })).toBeTruthy()
    })

    it('a failed record of the way out keeps the person on the page', async () => {
      const c = engineLike(encrypted)
      c.kitWaive.mockRejectedValue(new ApiError(500, 'test.engine.error.write'))
      await renderApp(c)
      fireEvent.click(await screen.findByLabelText(T('ui.backups.kit_waive')))
      fireEvent.click(next())
      expect(await screen.findByText(T('test.engine.error.write'))).toBeTruthy()
      expect(c.backupsApply).not.toHaveBeenCalled()
    })

    it('not encrypted: nothing of this is shown', async () => {
      const c = engineLike({ ...encrypted, encrypted: false, emergency_kit_needed: false })
      await renderApp(c)
      expect(await screen.findByText(T('ui.backups.existing'))).toBeTruthy()
      expect(screen.queryByText(T('ui.backups.kit_warning'))).toBeNull()
      expect(screen.queryByText(T('ui.kitwarn.heading'))).toBeNull()
      expect(screen.queryByLabelText(T('ui.backups.kit_waive'))).toBeNull()
      expect(next().disabled).toBe(false)
    })

    it('already proven for this Home Assistant: the confirmation instead of asking again', async () => {
      const c = engineLike({ ...encrypted, emergency_kit_needed: false, kit_proven: true })
      await renderApp(c)
      expect(await screen.findByText(T('ui.backups.kit_ok'))).toBeTruthy()
      expect(screen.queryByLabelText(T('ui.backups.kit_file_label'))).toBeNull()
      expect(next().disabled).toBe(false)
    })
  })
})
