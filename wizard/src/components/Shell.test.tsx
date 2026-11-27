import { fireEvent, screen, waitFor } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import type { StepId } from '../api/types.ts'
import { fakeClient, makeState, T } from '../test/fixture.ts'
import { openFolds, renderApp } from '../test/render.tsx'

describe('how the program stops', () => {
  it('is said on the last page, behind "Details", and no longer in the rail or the foot of every page', async () => {
    for (const step of ['welcome', 'find', 'access'] as StepId[]) {
      const { unmount } = await renderApp(fakeClient(makeState(step)))
      expect(screen.queryByText(T('ui.common.stops_note'))).toBeNull()
      unmount()
    }
    await renderApp(fakeClient(makeState('done')))
    expect(screen.queryByText(T('ui.common.stops_note'))).toBeNull()
    openFolds()
    expect(screen.getByText(T('ui.common.stops_note'))).toBeTruthy()
  })

  it('the rail says one short line, then the link, the report and the version, at the foot of the part that scrolls (the pickers stay pinned)', async () => {
    await renderApp(fakeClient(makeState('find')))
    const note = document.querySelector('.side-note') as HTMLElement
    expect(note.textContent).toContain(T('ui.common.local_note'))
    expect(note.textContent).toContain(T('ui.promise.rail_link'))
    expect(note.textContent).toContain(T('ui.report.button'))
    expect(note.textContent).toContain(T('ui.rail.version', { version: '0.3.0-test' }))
    expect(note.closest('.side-scroll')).not.toBeNull()
    expect(document.querySelector('.side-pickers')?.closest('.side-scroll')).toBeNull()
  })

  it('the language label is visible text beside the chooser, on every page and after a switch', async () => {
    const visible = () => {
      const labels = document.querySelectorAll('.lang-label')
      expect(labels.length).toBeGreaterThan(0)
      for (const l of labels) {
        const span = l.querySelector('span') as HTMLElement
        expect(span.textContent).toBe(T('ui.common.language'))
        expect(span.className).not.toContain('sr-only')
        expect(l.className).not.toContain('sr-only')
      }
    }
    for (const step of ['welcome', 'find', 'install', 'access', 'done'] as StepId[]) {
      const { unmount } = await renderApp(fakeClient(makeState(step)))
      visible()
      unmount()
    }
    const c = fakeClient(makeState('done'))
    await renderApp(c)
    fireEvent.change(screen.getAllByLabelText(T('ui.common.language'))[0], { target: { value: 'da' } })
    await waitFor(() => expect(c.setLang).toHaveBeenCalledWith('da'))
    visible()
  })
})
