import { act, fireEvent, screen, waitFor, within } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ApiError } from '../api/client.ts'
import type { Assistant, Change, ExposeEntity, ExposeView, JournalEntry, StepId } from '../api/types.ts'
import { BASE, fakeClient, makeAssistant, FACTS_OS, LINKS, makeState, T } from '../test/fixture.ts'
import { renderApp } from '../test/render.tsx'

const assistants: Assistant[] = [
  makeAssistant({ id: 'claude_code', installed: true, found: 'app' }),
  makeAssistant({ id: 'codex', installed: true, found: 'app' }),
]
const ent = (id: string, name: string, o: Partial<ExposeEntity> = {}): ExposeEntity => ({
  entity_id: id, name, domain: id.split('.')[0], kind: 'onoff', exposed: false, preselected: false, ...o,
})
const view: ExposeView = {
  shared: [ent('light.a', 'Lamp A', { exposed: true })],
  rooms: [],
  other: [{ domain: 'light', risky: false, entities: [ent('light.b', 'Lamp B', { preselected: true })] }],
  locks: { devices: [], loose: [ent('lock.front', 'Front lock', { kind: 'unlock', risky: true })] },
}
const plan: Change[] = [
  { kind: 'token', target: 't', text: 'test.engine.change.token', params: { name: 'tok-1' } },
  { kind: 'mcp_entry', target: 'm', text: 'test.engine.change.mcp', params: {} },
  { kind: 'config_file', target: '/home/u/.codex/config.toml', text: 'test.engine.change.file', params: { assistant: 'Codex' } },
]

function setup() {
  const c = fakeClient(makeState('assistants'))
  c.getAssistants.mockResolvedValue({ assistants })
  c.getExpose.mockResolvedValue(view)
  c.connectPlan.mockResolvedValue({ plan_id: 'plan-1', changes: plan })
  return c
}
/** Nothing is ticked by itself on the Assistants page: tick both. */
async function pickBoth() {
  for (const id of ['claude_code', 'codex']) {
    fireEvent.click(await screen.findByRole('checkbox', { name: new RegExp(T(`ui.assistant.${id}.name`)) }))
  }
}
/** Walks Assistants -> Access -> Connect, as the user does; picks live in the page. */
async function renderAtConnect(c: ReturnType<typeof setup>) {
  await renderApp(c)
  await pickBoth()
  fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
  fireEvent.click(await screen.findByLabelText(T('ui.access.control.title')))
  fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
  await screen.findByRole('heading', { level: 1, name: T('step.connect.title') })
}
const review = () => screen.getByRole('button', { name: T('ui.connect.review') }) as HTMLButtonElement

/** A client that opens straight on Connect, as after a reload. */
function fakeClientAt(c: ReturnType<typeof setup>) {
  c.getState.mockResolvedValue(makeState('connect'))
  return c
}

describe('Connect', () => {
  it('shows the plan before anything is applied, and applies only on the explicit click', async () => {
    const c = setup()
    let finish: (v: unknown) => void = () => {}
    c.connectApply.mockReturnValue(new Promise((r) => (finish = r)))
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    await screen.findByText(T('test.engine.change.token', { name: 'tok-1' }))
    expect(c.connectPlan).toHaveBeenCalledWith({ assistants: ['claude_code', 'codex'], expose: ['light.b'], confirm_risky: [], replace_foreign: [], level: 'control', confirm_full: false })
    expect(screen.getByText(T('ui.connect.plan_intro'))).toBeTruthy()
    expect(c.connectApply).not.toHaveBeenCalled()

    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.apply') }))
    await waitFor(() => expect(c.connectApply).toHaveBeenCalledTimes(1))
    expect(c.connectApply.mock.calls[0][0]).toEqual({ ...c.connectPlan.mock.calls[0][0], plan_id: 'plan-1' })

    // Live events update the rows while apply runs.
    act(() => c.emit.connect({ index: 0, change: { ...plan[0], ok: true } } as never))
    const rows = document.querySelectorAll('.plan-row')
    expect(rows[0].className).toContain('is-ok')
    expect(rows[1].className).toContain('is-running')
    expect(screen.getByText(T('ui.connect.progress.other', { n: 1, total: 3 }))).toBeTruthy()

    act(() =>
      finish({
        changes: [
          { ...plan[0], ok: true },
          { ...plan[1], ok: true },
          { ...plan[2], ok: false, error: 'test.engine.error.write' },
        ],
        verify: { claude_code: { ok: true, tools: 12 }, codex: { ok: false, tools: 0, error: 'test.engine.error.verify' } },
      }),
    )
    expect(await screen.findByText(T('test.engine.error.write'))).toBeTruthy()
    // The verify failure sits next to Codex, the success next to Claude Code.
    const codex = document.querySelector('[data-assistant="codex"]') as HTMLElement
    expect(within(codex).getByText(T('test.engine.error.verify'))).toBeTruthy()
    expect(within(codex).getByText(T('ui.connect.verify_failed', { name: T('ui.assistant.codex.name') }))).toBeTruthy()
    const cc = document.querySelector('[data-assistant="claude_code"]') as HTMLElement
    expect(within(cc).getByText(T('ui.connect.verify_ok.other', { name: T('ui.assistant.claude_code.name'), tools: 12 }))).toBeTruthy()
    expect(within(cc).getByText(T('ui.assistant.claude_code.restart'))).toBeTruthy()
    // Partial failure: the engine did not mark the step done, so Continue stays off.
    expect((screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement).disabled).toBe(true)
  })

  it('Continue follows the engine: enabled only when State.steps.connect is done', async () => {
    const c = setup()
    c.connectApply.mockImplementation(async () => {
      c.engine.setStep('connect', 'done')
      return { changes: plan.map((p) => ({ ...p, ok: true })), verify: { claude_code: { ok: true, tools: 3 }, codex: { ok: true, tools: 3 } } }
    })
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    await screen.findByText(T('ui.connect.applied_ok'))
    await waitFor(() => expect((screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement).disabled).toBe(false))
  })

  it('retry after a failed apply plans again and needs the click again', async () => {
    const c = setup()
    c.connectApply.mockRejectedValueOnce(new ApiError(502, 'test.engine.error.unreachable'))
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.common.retry') }))
    await waitFor(() => expect(c.connectPlan).toHaveBeenCalledTimes(2))
    expect(c.connectApply).toHaveBeenCalledTimes(1)
    expect(await screen.findByRole('button', { name: T('ui.connect.apply') })).toBeTruthy()
  })

  it('a risky kind needs its own confirmation, which is sent as confirm_risky', async () => {
    const c = setup()
    await renderAtConnect(c)
    fireEvent.click(await screen.findByRole('checkbox', { name: /Front lock/ }))
    expect(review().disabled).toBe(true)
    expect(screen.getByText(T('ui.connect.hint_confirm'))).toBeTruthy()
    fireEvent.click(screen.getByLabelText(T('ui.expose.locks_confirm')))
    expect(review().disabled).toBe(false)
    fireEvent.click(review())
    await waitFor(() => expect(c.connectPlan).toHaveBeenCalled())
    expect(c.connectPlan.mock.calls[0][0]).toMatchObject({ expose: ['light.b', 'lock.front'], confirm_risky: ['lock'] })
  })

  it('risky kinds are never pre-selected and already shared entities stay shared', async () => {
    await renderAtConnect(setup())
    expect(((await screen.findByRole('checkbox', { name: /Front lock/ })) as HTMLInputElement).checked).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: new RegExp(T('ui.expose.shared_heading')) }))
    const shared = screen.getByLabelText(new RegExp('Lamp A')) as HTMLInputElement
    expect(shared.checked).toBe(true)
    expect(shared.disabled).toBe(true)
  })

  it('cannot continue before the changes are made, and shows a plan error', async () => {
    const c = setup()
    c.connectPlan.mockRejectedValue(new ApiError(400, 'test.engine.error.unreachable'))
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    expect((screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement).disabled).toBe(true)
    fireEvent.click(review())
    expect(await screen.findByText(T('test.engine.error.unreachable'))).toBeTruthy()
    expect(c.connectApply).not.toHaveBeenCalled()
  })

  it('after a reload with no assistant picked, explains and offers the way back', async () => {
    const c = setup()
    c.goto.mockImplementation(async (step: string) => makeState(step as 'assistants'))
    await renderApp(fakeClientAt(c))
    // The review button appears only once the devices are loaded, and then the
    // same sentence is also its hint: wait for the button, then count both.
    const btn = (await screen.findByRole('button', { name: T('ui.connect.review') })) as HTMLButtonElement
    expect(btn.disabled).toBe(true)
    expect(screen.getAllByText(T('ui.connect.no_assistant'))).toHaveLength(2)
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.no_assistant_back') }))
    await waitFor(() => expect(c.goto).toHaveBeenCalledWith('assistants'))
  })

  it('a repeated connect event updates its row; a not-attempted row is not a failure', async () => {
    const c = setup()
    let finish: (v: unknown) => void = () => {}
    c.connectApply.mockReturnValue(new Promise((r) => (finish = r)))
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    await waitFor(() => expect(c.connectApply).toHaveBeenCalled())
    act(() => c.emit.connect({ index: 1, change: { ...plan[1], ok: false, error: 'test.engine.error.write' } } as never))
    act(() => c.emit.connect({ index: 1, change: { ...plan[1], ok: true } } as never))
    expect(document.querySelectorAll('.plan-row')[1].className).toContain('is-ok')
    act(() =>
      finish({
        changes: [
          { ...plan[0], ok: false, error: 'engine.code.nobody.knows' },
          { ...plan[1], ok: false, error: 'engine.not_attempted' },
          { ...plan[2], ok: false, error: 'engine.not_attempted' },
        ],
        verify: {},
      }),
    )
    expect(await screen.findByText(T('ui.plan.error_unknown'))).toBeTruthy()
    expect(screen.getAllByText(T('ui.plan.state.skipped'))).toHaveLength(2)
    expect(screen.getByText(T('ui.connect.applied_stopped.other', { made: 0, total: 3 }))).toBeTruthy()
  })

  it('verify ok but the settings file failed: both facts are shown for that assistant', async () => {
    const c = setup()
    c.connectApply.mockResolvedValue({
      changes: [{ ...plan[0], ok: true }, { ...plan[1], ok: true }, { ...plan[2], params: { assistant: 'Codex', assistant_id: 'codex' }, ok: false, error: 'test.engine.error.write' }],
      verify: { codex: { ok: true, tools: 4 } },
    })
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    const name = T('ui.assistant.codex.name')
    const row = (await screen.findByText(T('ui.connect.verify_ok.other', { name, tools: 4 }))).closest('[data-assistant="codex"]') as HTMLElement
    expect(within(row).getByText(T('ui.connect.verify_ok.other', { name, tools: 4 }))).toBeTruthy()
    expect(within(row).getByText(T('ui.connect.verify_files_failed', { name }))).toBeTruthy()
    expect(row.className).toContain('is-failed')
  })

  it('apply sends the plan_id on screen; plan_changed re-plans, explains, and needs the click again', async () => {
    const c = setup()
    const plan2: Change[] = [...plan, { kind: 'expose', target: 'e', text: 'test.engine.change.expose', params: { count: '9' } }]
    c.connectPlan.mockResolvedValueOnce({ plan_id: 'plan-1', changes: plan }).mockResolvedValueOnce({ plan_id: 'plan-2', changes: plan2 })
    c.connectApply.mockRejectedValueOnce(new ApiError(409, 'engine.plan_changed'))
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    await waitFor(() => expect(c.connectApply).toHaveBeenCalledTimes(1))
    expect(c.connectApply.mock.calls[0][0]).toMatchObject({ plan_id: 'plan-1' })
    expect(await screen.findByText(T('ui.connect.plan_changed'))).toBeTruthy()
    expect(await screen.findByText(T('test.engine.change.expose', { count: '9' }))).toBeTruthy()
    expect(c.connectPlan).toHaveBeenCalledTimes(2)
    expect(c.connectApply).toHaveBeenCalledTimes(1)
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.apply') }))
    await waitFor(() => expect(c.connectApply).toHaveBeenCalledTimes(2))
    expect(c.connectApply.mock.calls[1][0]).toMatchObject({ plan_id: 'plan-2' })
  })

  it('expose rows fold out their names; a file path appears once; applied rows use the done sentence', async () => {
    const c = setup()
    const rows: Change[] = [
      { kind: 'expose', target: 'e', text: 'test.engine.change.expose', params: { count: '2', names: 'Lamp B\nFront lock' } },
      { kind: 'config_file', target: '/home/u/.codex/config.toml', text: 'test.engine.change.file', params: { assistant: 'Codex', file: '/home/u/.codex/config.toml' } },
    ]
    c.connectPlan.mockResolvedValue({ plan_id: 'p', changes: rows })
    c.connectApply.mockResolvedValue({ changes: [{ ...rows[0], text: 'test.engine.journal.token', params: { ...rows[0].params, name: 'done-0' }, ok: true }, { ...rows[1], ok: true }], verify: {} })
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    const fold = await screen.findByText(T('ui.plan.show_names', { count: '2' }))
    const details = fold.closest('details') as HTMLDetailsElement
    expect(details.open).toBe(false)
    expect(within(details).getByText('Front lock')).toBeTruthy()
    // the sentence names the file by its own name; the full place is behind Details, closed
    const place = screen.getAllByText('/home/u/.codex/config.toml')
    expect(place).toHaveLength(1)
    expect((place[0].closest('details') as HTMLDetailsElement).open).toBe(false)
    expect(screen.getByText(T('test.engine.change.file', { assistant: 'Codex', file: 'config.toml' }))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.apply') }))
    expect(await screen.findByText(T('test.engine.journal.token', { name: 'done-0' }))).toBeTruthy()
    expect(screen.queryByText(T('test.engine.change.expose', { count: '2' }))).toBeNull()
  })

  describe('the share list', () => {
    const dev = (id: string, name: string, entities: ExposeEntity[], more: ExposeEntity[] = []) => ({ id, name, entities, more })
    const sensor = (id: string, name: string, o: Partial<ExposeEntity> = {}) => ent(`sensor.${id}`, name, { kind: 'read', preselected: true, ...o })
    const rich: ExposeView = {
      shared: [ent('light.a', 'Lamp A', { exposed: true })],
      rooms: [
        {
          id: 'kitchen',
          name: 'Kitchen',
          devices: [
            dev('d1', 'Fridge', [sensor('fridge_temp', 'Fridge temperature', { device: 'Fridge' }), ent('switch.fridge_plug', 'Fridge plug', { risky: true, device: 'Fridge' }), sensor('fridge_door', 'Fridge door', { preselected: false })], [
              sensor('fridge_signal', 'Fridge signal', { diagnostic: true, preselected: false }),
            ]),
          ],
        },
        { id: '', name: '', devices: [dev('d9', 'Titan', [sensor('titan_cpu', 'Titan CPU')])] },
      ],
      other: [
        { domain: 'fan', risky: false, entities: [ent('fan.a', 'Fan A')] },
        { domain: 'air_quality', risky: false, entities: [ent('air_quality.x', 'Air X', { kind: 'read' })] },
      ],
      locks: {
        devices: [dev('dd', 'Aqara door lock', [ent('lock.door', 'Door', { kind: 'unlock', risky: true, device: 'Aqara door lock' }), sensor('actuator', 'Actuator', { preselected: false, device: 'Aqara door lock' })])],
        loose: [ent('alarm_control_panel.house', 'House alarm', { kind: 'alarm', risky: true })],
      },
    }
    const open = (name: RegExp) => fireEvent.click(screen.getByRole('button', { name }))
    async function atList(v: ExposeView = rich) {
      const c = setup()
      c.getExpose.mockResolvedValue(v)
      await renderAtConnect(c)
      await screen.findByRole('button', { name: /^Fridge/ })
      return c
    }
    const sent = (c: ReturnType<typeof setup>) => {
      fireEvent.click(review())
      return waitFor(() => expect(c.connectPlan).toHaveBeenCalled()).then(() => c.connectPlan.mock.calls[0][0])
    }

    it('shows a closed fold per device with its entry count and how many are picked, and opens it with its button', async () => {
      await atList()
      const fridge = screen.getByRole('button', { name: /^Fridge/ })
      expect(fridge.getAttribute('aria-expanded')).toBe('false')
      expect(fridge.textContent).toContain(T('ui.expose.device_status.other', { n: 4, ticked: 1 }))
      expect(screen.queryByText('Fridge temperature')).toBeNull() // closed: not even drawn
      fireEvent.click(fridge)
      expect(fridge.getAttribute('aria-expanded')).toBe('true')
      const box = screen.getByRole('checkbox', { name: /Fridge temperature/ }) as HTMLInputElement
      expect(box.checked).toBe(true)
      // the checkbox is named by the entry and its device; the kind is said in words
      expect(box.closest('label')?.textContent).toContain(T('ui.expose.of_device', { device: 'Fridge' }).trim().replace(/^\(|\)$/g, ''))
      expect(box.closest('label')?.textContent).toContain(T('ui.expose.kind.read'))
      fireEvent.click(screen.getByRole('checkbox', { name: /Fridge door/ }))
      expect(fridge.textContent).toContain(T('ui.expose.device_status.other', { n: 4, ticked: 2 }))
      expect(screen.getByText(T('ui.expose.total', { n: 4, total: 11 }))).toBeTruthy()
    })

    it('rooms come first, the devices without a room and the entries without a device after them', async () => {
      await atList()
      const text = document.body.textContent ?? ''
      const at = (s: string) => text.indexOf(s)
      expect(at('Kitchen')).toBeGreaterThan(-1)
      expect(at(T('ui.expose.no_room'))).toBeGreaterThan(at('Kitchen'))
      expect(at(T('ui.expose.other_heading'))).toBeGreaterThan(at('Titan'))
      expect(at(T('ui.expose.locks_heading'))).toBeGreaterThan(at(T('ui.expose.other_heading')))
      // an unknown kind reads as words, never as the raw id
      expect(screen.getByRole('button', { name: /Air quality/ })).toBeTruthy()
      expect(screen.queryByText('air_quality')).toBeNull()
    })

    it('all picks what is not marked as needing care and not under More; none clears the device', async () => {
      await atList()
      open(/^Fridge/)
      fireEvent.click(screen.getByRole('button', { name: new RegExp(`${T('ui.connect.select_none')}.*Fridge`) }))
      expect((screen.getByRole('checkbox', { name: /Fridge temperature/ }) as HTMLInputElement).checked).toBe(false)
      fireEvent.click(screen.getByRole('button', { name: new RegExp(`${T('ui.connect.select_all')}.*Fridge`) }))
      expect((screen.getByRole('checkbox', { name: /Fridge temperature/ }) as HTMLInputElement).checked).toBe(true)
      expect((screen.getByRole('checkbox', { name: /Fridge door/ }) as HTMLInputElement).checked).toBe(true)
      expect((screen.getByRole('checkbox', { name: /Fridge plug/ }) as HTMLInputElement).checked).toBe(false)
      open(new RegExp(T('ui.expose.more', { n: 1 }).replace(/[()]/g, '\\$&')))
      expect((screen.getByRole('checkbox', { name: /Fridge signal/ }) as HTMLInputElement).checked).toBe(false)
    })

    it('puts diagnostic entries in a second closed fold, never picked, and marks what needs care', async () => {
      await atList()
      open(/^Fridge/)
      const more = screen.getByRole('button', { name: new RegExp(T('ui.expose.more', { n: 1 }).replace(/[()]/g, '\\$&')) })
      expect(more.getAttribute('aria-expanded')).toBe('false')
      expect(screen.queryByText('Fridge signal')).toBeNull()
      fireEvent.click(more)
      expect(screen.getByText(T('ui.expose.more_note'))).toBeTruthy()
      expect((screen.getByRole('checkbox', { name: /Fridge signal/ }) as HTMLInputElement).checked).toBe(false)
      expect(screen.getByRole('checkbox', { name: /Fridge plug/ }).closest('label')?.textContent).toContain(T('ui.expose.needs_care'))
    })

    it('a risky entry inside a device needs the confirmation of its kind', async () => {
      const c = await atList()
      open(/^Fridge/)
      fireEvent.click(screen.getByRole('checkbox', { name: /Fridge plug/ }))
      expect(review().disabled).toBe(true)
      fireEvent.click(screen.getByLabelText(T('ui.connect.risky_confirm', { risk: T('ui.risk.switch'), kind: T('ui.domain.switch') })))
      expect(review().disabled).toBe(false)
      expect(await sent(c)).toMatchObject({ confirm_risky: ['switch'] })
      expect(c.connectPlan.mock.calls[0][0].expose).toContain('switch.fridge_plug')
    })

    it('has the locks and alarms group last with whole devices, offers no "all", and needs its one confirmation', async () => {
      const c = await atList()
      const heading = screen.getByRole('heading', { name: T('ui.expose.locks_heading') })
      const section = heading.closest('section') as HTMLElement
      // the plain sensor of the lock device is in the group, not in a room
      open(/^Aqara door lock/)
      expect(within(section).getByRole('checkbox', { name: /Actuator/ })).toBeTruthy()
      expect(within(section).queryByRole('button', { name: new RegExp(T('ui.connect.select_all')) })).toBeNull()
      // nothing in it is picked for the person
      expect((within(section).getByRole('checkbox', { name: /Actuator/ }) as HTMLInputElement).checked).toBe(false)
      expect((within(section).getByRole('checkbox', { name: /House alarm/ }) as HTMLInputElement).checked).toBe(false)
      expect(within(section).queryByLabelText(T('ui.expose.locks_confirm'))).toBeNull()
      // the sensor alone needs the confirmation too
      fireEvent.click(within(section).getByRole('checkbox', { name: /Actuator/ }))
      expect(review().disabled).toBe(true)
      fireEvent.click(within(section).getByLabelText(T('ui.expose.locks_confirm')))
      expect(review().disabled).toBe(false)
      fireEvent.click(within(section).getByRole('checkbox', { name: /House alarm/ }))
      const req = await sent(c)
      expect(req.expose).toEqual(expect.arrayContaining(['sensor.actuator', 'alarm_control_panel.house']))
      expect(req.confirm_risky).toEqual(['alarm_control_panel'])
    })

    it('says what will be shared as a running total', async () => {
      await atList()
      // Lamp A is shared; Fridge temperature and Titan CPU are picked for the person: 3 of the 11
      expect(screen.getByText(T('ui.expose.total', { n: 3, total: 11 }))).toBeTruthy()
      open(/^Titan/)
      fireEvent.click(screen.getByRole('checkbox', { name: /Titan CPU/ }))
      expect(screen.getByText(T('ui.expose.total', { n: 2, total: 11 }))).toBeTruthy()
    })

    it('searches devices and entries by name and opens what it finds', async () => {
      await atList()
      fireEvent.change(screen.getByLabelText(T('ui.expose.search_label')), { target: { value: 'signal' } })
      const box = await screen.findByRole('checkbox', { name: /Fridge signal/ })
      expect(box).toBeTruthy()
      expect(screen.queryByRole('button', { name: /^Titan/ })).toBeNull()
      expect(screen.queryByText('Titan CPU')).toBeNull()
      // a device that matches shows all its entries
      fireEvent.change(screen.getByLabelText(T('ui.expose.search_label')), { target: { value: 'titan' } })
      expect(await screen.findByRole('checkbox', { name: /Titan CPU/ })).toBeTruthy()
      fireEvent.change(screen.getByLabelText(T('ui.expose.search_label')), { target: { value: 'zzz' } })
      expect(await screen.findByText(T('ui.expose.search_none', { query: 'zzz' }))).toBeTruthy()
      // clearing it brings the closed list back
      fireEvent.change(screen.getByLabelText(T('ui.expose.search_label')), { target: { value: '' } })
      await screen.findByRole('button', { name: /^Fridge/ })
      expect(screen.queryByText('Titan CPU')).toBeNull()
    })

    it('a pick inside a closed device is still sent in the plan request', async () => {
      const c = await atList()
      open(/^Fridge/)
      fireEvent.click(screen.getByRole('checkbox', { name: /Fridge door/ }))
      open(/^Fridge/) // closed again
      expect(screen.queryByText('Fridge door')).toBeNull()
      expect((await sent(c)).expose).toContain('sensor.fridge_door')
    })

    it('lists 1500 entries and stays usable', async () => {
      const devices = Array.from({ length: 300 }, (_, d) =>
        dev(`d${d}`, `Device ${d}`, Array.from({ length: 5 }, (_, i) => sensor(`e${d}_${i}`, `Entry ${d}-${i}`, { device: `Device ${d}` }))),
      )
      const big: ExposeView = { shared: [], rooms: Array.from({ length: 10 }, (_, r) => ({ id: `r${r}`, name: `Room ${r}`, devices: devices.slice(r * 30, r * 30 + 30) })), other: [], locks: { devices: [], loose: [] } }
      const t0 = performance.now()
      const c = setup()
      c.getExpose.mockResolvedValue(big)
      await renderAtConnect(c)
      await screen.findByText(T('ui.expose.total', { n: 1500, total: 1500 }))
      expect(document.querySelectorAll('.entity')).toHaveLength(0) // closed devices draw nothing
      open(/^Device 7 /)
      expect(document.querySelectorAll('.entity')).toHaveLength(5)
      fireEvent.change(screen.getByLabelText(T('ui.expose.search_label')), { target: { value: 'Entry 299-4' } })
      expect(await screen.findByRole('checkbox', { name: /Entry 299-4/ })).toBeTruthy()
      expect(performance.now() - t0).toBeLessThan(12_000)
    }, 20_000)
  })

  it('a list that could not be grouped says so, in words; a normal one does not', async () => {
    const c = setup()
    c.getExpose.mockResolvedValue({ ...view, ungrouped: true })
    await renderAtConnect(c)
    expect(await screen.findByText(T('ui.expose.ungrouped'))).toBeTruthy()
  })

  it('a note about files that were not copied from Home Assistant shows under the applied row, with the name only', async () => {
    const c = setup()
    const row: Change = { kind: 'workdir', target: '/home/u/ha-config', text: 'test.engine.change.workdir', params: { folder: '/home/u/ha-config' } }
    c.connectPlan.mockResolvedValue({ plan_id: 'p', changes: [row] })
    c.connectApply.mockResolvedValue({ changes: [{ ...row, ok: true, text: 'test.engine.journal.token', params: { name: 'x', skipped: 'ha_ssh.ps1, ws.py', undo_note: 'test.engine.note.own' } }], verify: {} })
    await renderAtConnect(c)
    await screen.findByText('Lamp B')
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    expect(await screen.findByText(T('test.engine.note.own', { skipped: 'ha_ssh.ps1, ws.py' }))).toBeTruthy()
  })

  it('the expose page link comes from State.links and opens in a new tab', async () => {
    await renderAtConnect(setup())
    const link = await screen.findByRole('link', { name: new RegExp(T('ui.connect.expose_link')) })
    expect(link.getAttribute('href')).toBe(LINKS.expose)
    expect(link.getAttribute('target')).toBe('_blank')
    expect(link.getAttribute('rel')).toBe('noopener noreferrer')
  })
})

describe('Connect with the Full helper level', () => {
  const fullPlan: Change[] = [
    { kind: 'token', target: 't', text: 'test.engine.change.token', params: { name: 'tok-1' } },
    { kind: 'ssh_key', target: '~/.ssh/ha', text: 'test.engine.change.ssh_key', params: { path: '~/.ssh/ha' } },
    { kind: 'ssh_app', target: 'a0d7b954_ssh', text: 'test.engine.change.ssh_app', params: {} },
    { kind: 'ssh_login', target: 'ssh', text: 'test.engine.change.ssh_login', params: {} },
    { kind: 'profile', target: '~/.profile', text: 'test.engine.change.profile', params: { path: '~/.profile' } },
    { kind: 'workdir', target: '~/ha-config', text: 'test.engine.change.workdir', params: { folder: '~/ha-config' } },
  ]
  async function renderFull() {
    const c = fakeClient(makeState('assistants', { facts: FACTS_OS }))
    c.getAssistants.mockResolvedValue({ assistants })
    c.getExpose.mockResolvedValue(view)
    c.connectPlan.mockResolvedValue({ plan_id: 'plan-f', changes: fullPlan })
    // The engine keeps the facts when the step changes.
    let cur = makeState('assistants', { facts: FACTS_OS })
    c.getState.mockImplementation(async () => cur)
    c.goto.mockImplementation(async (step: StepId) => (cur = makeState(step, { facts: FACTS_OS })))
    await renderApp(c)
    await pickBoth()
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
    fireEvent.click(await screen.findByLabelText(T('ui.access.full.title')))
    fireEvent.click(screen.getByLabelText(T('ui.access.full.confirm')))
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
    await screen.findByRole('heading', { level: 1, name: T('step.connect.title') })
    await screen.findByText('Lamp B')
    return c
  }

  it('sends level full and the confirmation, and lists the new kinds with their texts', async () => {
    const c = await renderFull()
    fireEvent.click(review())
    await screen.findByText(T('test.engine.change.ssh_app'))
    expect(c.connectPlan).toHaveBeenCalledWith({ assistants: ['claude_code', 'codex'], expose: ['light.b'], confirm_risky: [], replace_foreign: [], level: 'full', confirm_full: true })
    expect(screen.getByText(T('test.engine.change.ssh_key', { path: 'ha' }))).toBeTruthy()
    expect(screen.getByText(T('test.engine.change.ssh_login'))).toBeTruthy()
    expect(screen.getByText(T('test.engine.change.profile', { path: '.profile' }))).toBeTruthy()
    expect(screen.getByText(T('test.engine.change.workdir', { folder: 'ha-config' }))).toBeTruthy()
  })

  it('each note in an assistant\'s own instructions file can be unticked (default on); the plan is made again without it', async () => {
    const c = await renderFull()
    const note = (id: string, text: string): Change => ({ kind: 'instructions', target: `/home/u/.${id}/F.md`, text, params: { assistant: id, assistant_id: id, file: `/home/u/.${id}/F.md` } })
    c.connectPlan.mockImplementation(async (req: { skip_notes?: string[] }) => {
      const skipped = req.skip_notes ?? []
      return {
        plan_id: skipped.length ? 'plan-skip' : 'plan-f',
        changes: [
          ...fullPlan,
          ...['claude_code', 'codex'].map((id) => note(id, skipped.includes(id) ? 'test.engine.change.declined.plan' : 'test.engine.change.add.plan')),
        ],
      }
    })
    fireEvent.click(review())
    const boxes = (await screen.findAllByRole('checkbox', { name: new RegExp(T('ui.connect.note_label', { name: '.*' })) })) as HTMLInputElement[]
    expect(boxes).toHaveLength(2)
    expect(boxes.every((b) => b.checked)).toBe(true)
    expect(c.connectPlan.mock.calls[0][0].skip_notes).toBeUndefined()
    // untick ChatGPT's: a new plan is asked for with exactly that assistant skipped
    fireEvent.click(screen.getByRole('checkbox', { name: T('ui.connect.note_label', { name: T('ui.assistant.codex.name') }) }))
    await waitFor(() => expect(c.connectPlan.mock.calls.at(-1)?.[0].skip_notes).toEqual(['codex']))
    await waitFor(() => expect((screen.getByRole('checkbox', { name: T('ui.connect.note_label', { name: T('ui.assistant.codex.name') }) }) as HTMLInputElement).checked).toBe(false))
    expect((screen.getByRole('checkbox', { name: T('ui.connect.note_label', { name: T('ui.assistant.claude_code.name') }) }) as HTMLInputElement).checked).toBe(true)
    // apply sends the same request and the new plan id
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.apply') }))
    await waitFor(() => expect(c.connectApply).toHaveBeenCalled())
    expect(c.connectApply.mock.calls[0][0]).toMatchObject({ plan_id: 'plan-skip', skip_notes: ['codex'], level: 'full' })
  })

  it('a failed ssh_app row shows its error and the rest are not attempted', async () => {
    const c = await renderFull()
    c.connectApply.mockResolvedValue({
      changes: [
        { ...fullPlan[0], ok: true },
        { ...fullPlan[1], ok: true },
        { ...fullPlan[2], ok: false, error: 'test.engine.error.ssh_app' },
        ...fullPlan.slice(3).map((p) => ({ ...p, ok: false, error: 'engine.not_attempted' })),
      ],
      verify: {},
    })
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    expect(await screen.findByText(T('test.engine.error.ssh_app'))).toBeTruthy()
    expect(c.connectApply.mock.calls[0][0]).toMatchObject({ level: 'full', confirm_full: true, plan_id: 'plan-f' })
    expect(screen.getAllByText(T('ui.plan.state.skipped'))).toHaveLength(3)
  })

  it('Full chosen but the facts lose the Supervisor: no plan can be asked for, and the way back to Access is offered', async () => {
    const c = await renderFull()
    act(() => c.emit.state(makeState('connect', { facts: { ...FACTS_OS, has_supervisor: false } })))
    expect(await screen.findByText(T('ui.connect.full_unavailable'))).toBeTruthy()
    expect(screen.queryByRole('button', { name: T('ui.connect.review') })).toBeNull()
    expect(c.connectPlan).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.full_back') }))
    expect(await screen.findByRole('heading', { level: 1, name: T('step.access.title') })).toBeTruthy()
  })

  const made = (id: string, kind: string, address?: string): JournalEntry => ({ id, time: '2026-11-22T10:00:00Z', kind, target: kind, text: 'test.engine.journal.token', params: { name: `made-${id}`, address: address ?? BASE }, undone: false })
  const failedApply = (ids: string[] = ['j1', 'j2']) => ({
    changes: [{ ...fullPlan[0], ok: true, journal_id: ids[0] }, { ...fullPlan[1], ok: true, journal_id: ids[1] }, { ...fullPlan[2], ok: false, error: 'test.engine.error.ssh_app' }, ...fullPlan.slice(3).map((p) => ({ ...p, ok: false, error: 'engine.not_attempted' }))],
    verify: {},
  })
  const applyIt = async () => {
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
  }

  it('a half-made apply offers to take back what was done; undo asks first, shows the results, and the plan can be made again', async () => {
    const c = await renderFull()
    const j = [made('j1', 'token'), made('j2', 'ssh_key')]
    c.getJournal.mockResolvedValue({ entries: j })
    c.connectApply.mockResolvedValue(failedApply())
    c.undo.mockImplementation(async () => {
      c.getJournal.mockResolvedValue({ entries: [{ ...j[0], undone: true }, j[1]] })
      return { results: [{ id: 'j1', ok: true }, { id: 'j2', ok: false, error: 'engine.undo_skipped_changed' }] }
    })
    await applyIt()
    expect(await screen.findByText(T('ui.connect.takeback_heading'))).toBeTruthy()
    expect(screen.getByText(T('test.engine.journal.token', { name: 'made-j1' }))).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.takeback_button') }))
    expect(c.undo).not.toHaveBeenCalled()
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(['j1', 'j2']))
    expect(await screen.findByText(T('ui.done.undo_some_kept'))).toBeTruthy()
    expect(screen.getByText(T('ui.done.undone'))).toBeTruthy()
    // the list of "changes made" no longer describes the computer: the undo's own list replaces it
    expect(screen.queryByText(T('ui.connect.applied_heading'))).toBeNull()
    c.connectPlan.mockClear()
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.try_again') }))
    await waitFor(() => expect(c.connectPlan).toHaveBeenCalledTimes(1))
  })

  it('a fully good apply does not offer to take anything back', async () => {
    const c = await renderFull()
    c.getJournal.mockResolvedValue({ entries: [made('j1', 'token')] })
    c.connectApply.mockResolvedValue({ changes: fullPlan.map((p) => ({ ...p, ok: true })), verify: {} })
    await applyIt()
    await screen.findByText(T('ui.connect.applied_ok'))
    expect(screen.queryByText(T('ui.connect.takeback_heading'))).toBeNull()
  })

  it('when the first row failed and nothing was made, there is nothing to take back', async () => {
    const c = await renderFull()
    c.connectApply.mockResolvedValue({ changes: fullPlan.map((p, i) => ({ ...p, ok: false, error: i === 0 ? 'test.engine.error.write' : 'engine.not_attempted' })), verify: {} })
    await applyIt()
    await screen.findByText(T('test.engine.error.write'))
    expect(screen.queryByText(T('ui.connect.takeback_heading'))).toBeNull()
  })

  it('after a reload on Connect, active entries from an unfinished apply can be taken back', async () => {
    const c = setup()
    c.getState.mockResolvedValue(makeState('connect'))
    c.getJournal.mockResolvedValue({ entries: [made('j1', 'token')] })
    await renderApp(c)
    expect(await screen.findByText(T('ui.connect.earlier_heading'))).toBeTruthy()
    expect(screen.getByRole('button', { name: T('ui.connect.earlier_button') })).toBeTruthy()
  })

  it('on Connect with the step already done, the journal is not offered for undo', async () => {
    const c = setup()
    c.getState.mockResolvedValue(makeState('connect', { steps: { ...makeState('connect').steps, connect: 'done' } }))
    c.getJournal.mockResolvedValue({ entries: [made('j1', 'token')] })
    await renderApp(c)
    await screen.findByRole('heading', { level: 1, name: T('step.connect.title') })
    expect(screen.queryByText(T('ui.connect.takeback_heading'))).toBeNull()
  })
})

describe('Connect: what the undo panel lists is exactly what it undoes', () => {
  const plan2: Change[] = [
    { kind: 'token', target: 't', text: 'test.engine.change.token', params: { name: 'a' } },
    { kind: 'ssh_key', target: 'k', text: 'test.engine.change.ssh_key', params: { path: 'p' } },
    { kind: 'ssh_app', target: 'a', text: 'test.engine.change.ssh_app', params: {} },
  ]
  const entry = (id: string, kind: string, over: Partial<JournalEntry> = {}): JournalEntry => ({
    id, time: '2026-11-22T10:00:00Z', kind, target: kind, text: 'test.engine.journal.token', params: { name: `e-${id}`, address: BASE }, undone: false, ...over,
  })
  const failing = (ids: string[]) => ({
    changes: [
      { ...plan2[0], ok: true, journal_id: ids[0] },
      { ...plan2[1], ok: true, journal_id: ids[1] },
      { ...plan2[2], ok: false, error: 'test.engine.error.ssh_app' },
    ],
    verify: {},
  })
  async function open(journal: JournalEntry[]) {
    const c = fakeClient(makeState('assistants', { facts: FACTS_OS }))
    c.getAssistants.mockResolvedValue({ assistants })
    c.getExpose.mockResolvedValue(view)
    c.connectPlan.mockResolvedValue({ plan_id: 'p', changes: plan2 })
    c.getJournal.mockResolvedValue({ entries: journal })
    let cur = makeState('assistants', { facts: FACTS_OS })
    c.getState.mockImplementation(async () => cur)
    c.goto.mockImplementation(async (step: StepId) => (cur = makeState(step, { facts: FACTS_OS })))
    await renderApp(c)
    await pickBoth()
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
    fireEvent.click(await screen.findByLabelText(T('ui.access.full.title')))
    fireEvent.click(screen.getByLabelText(T('ui.access.full.confirm')))
    fireEvent.click(screen.getByRole('button', { name: T('ui.common.next') }))
    await screen.findByText('Lamp B')
    return c
  }
  const go = async () => {
    fireEvent.click(review())
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
  }
  const undoClicks = async (button: string) => {
    fireEvent.click(await screen.findByRole('button', { name: button }))
    fireEvent.click(screen.getByRole('button', { name: T('ui.done.undo_yes') }))
  }

  it('an older run and the backups are never listed or sent; only this apply is', async () => {
    const c = await open([entry('old1', 'token'), entry('old2', 'config_file'), entry('bk', 'backups'), entry('n1', 'token'), entry('n2', 'ssh_key')])
    c.connectApply.mockResolvedValue(failing(['n1', 'n2']))
    await go()
    await screen.findByText(T('ui.connect.takeback_heading'))
    expect(screen.getByText(T('test.engine.journal.token', { name: 'e-n1' }))).toBeTruthy()
    expect(screen.queryByText(T('test.engine.journal.token', { name: 'e-old1' }))).toBeNull()
    expect(screen.queryByText(T('test.engine.journal.token', { name: 'e-bk' }))).toBeNull()
    expect(document.querySelectorAll('.journal > li')).toHaveLength(2)
    await undoClicks(T('ui.connect.takeback_button'))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(['n1', 'n2']))
  })

  it('two failed applies in a row: the ids of both are listed and sent', async () => {
    const c = await open([entry('a1', 'token'), entry('a2', 'ssh_key'), entry('b1', 'token'), entry('b2', 'ssh_key')])
    c.connectApply.mockResolvedValueOnce(failing(['a1', 'a2'])).mockResolvedValueOnce(failing(['b1', 'b2']))
    await go()
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.try_again') }))
    fireEvent.click(await screen.findByRole('button', { name: T('ui.connect.apply') }))
    await waitFor(() => expect(c.connectApply).toHaveBeenCalledTimes(2))
    await waitFor(() => expect(document.querySelectorAll('.journal > li')).toHaveLength(4))
    await undoClicks(T('ui.connect.takeback_button'))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(['a1', 'a2', 'b1', 'b2']))
  })

  it('reload: only connect-kind entries of this address are listed and sent', async () => {
    const c = fakeClient(makeState('connect'))
    c.getAssistants.mockResolvedValue({ assistants })
    c.getExpose.mockResolvedValue(view)
    c.getJournal.mockResolvedValue({
      entries: [entry('t1', 'token'), entry('c1', 'config_file'), entry('bk', 'backups'), entry('sb', 'safety_backup'), entry('wd', 'workdir'), entry('x1', 'token', { params: { name: 'e-x1', address: 'http://other:8123' } }), entry('u1', 'token', { undone: true })],
    })
    await renderApp(c)
    expect(await screen.findByText(T('ui.connect.earlier_heading'))).toBeTruthy()
    expect(document.querySelectorAll('.journal > li')).toHaveLength(2)
    expect(screen.queryByText(T('test.engine.journal.token', { name: 'e-x1' }))).toBeNull()
    await undoClicks(T('ui.connect.earlier_button'))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(['t1', 'c1']))
  })

  it('reload: the assistants\' instructions notes of this address are taken back too; another address is not', async () => {
    const c = fakeClient(makeState('connect'))
    c.getAssistants.mockResolvedValue({ assistants })
    c.getExpose.mockResolvedValue(view)
    c.getJournal.mockResolvedValue({
      entries: [
        entry('t1', 'token'),
        entry('i1', 'instructions'),
        entry('i2', 'instructions', { params: { name: 'e-i2', address: 'http://other:8123' } }),
        entry('i3', 'instructions', { undone: true }),
      ],
    })
    await renderApp(c)
    expect(await screen.findByText(T('ui.connect.earlier_heading'))).toBeTruthy()
    expect(document.querySelectorAll('.journal > li')).toHaveLength(2)
    await undoClicks(T('ui.connect.earlier_button'))
    await waitFor(() => expect(c.undo).toHaveBeenCalledWith(['t1', 'i1']))
  })

  it('reload: entries of another Home Assistant only means no panel at all', async () => {
    const c = fakeClient(makeState('connect'))
    c.getAssistants.mockResolvedValue({ assistants })
    c.getExpose.mockResolvedValue(view)
    c.getJournal.mockResolvedValue({ entries: [entry('x1', 'token', { params: { name: 'e-x1', address: 'http://other:8123' } }), entry('bk', 'backups')] })
    await renderApp(c)
    await screen.findByRole('heading', { level: 1, name: T('step.connect.title') })
    expect(screen.queryByText(T('ui.connect.earlier_heading'))).toBeNull()
    expect(screen.queryByText(T('ui.connect.takeback_heading'))).toBeNull()
  })

  it('after the changes were made, going back shows what was done and a deliberate choose-again', async () => {
    const c = setup()
    c.getState.mockResolvedValue(makeState('connect', { steps: { ...makeState('connect').steps, connect: 'done' } }))
    await renderApp(c)
    expect(await screen.findByText(T('ui.connect.already_done'))).toBeTruthy()
    expect(screen.queryByRole('button', { name: T('ui.connect.review') })).toBeNull()
    expect((screen.getByRole('button', { name: T('ui.common.next') }) as HTMLButtonElement).disabled).toBe(false)
    fireEvent.click(screen.getByRole('button', { name: T('ui.connect.choose_again') }))
    expect(await screen.findByRole('button', { name: T('ui.connect.review') })).toBeTruthy()
  })
})
