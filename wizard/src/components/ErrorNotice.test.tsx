import { cleanup, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../api/client.ts'
import { makeI18n, I18nContext } from '../i18n.ts'
import { makeCatalog, texts } from '../test/fixture.ts'
import { WizardContext, type Wizard } from '../context.ts'
import ErrorNotice from './ErrorNotice.tsx'

const TOKEN = 'FAKE-TOKEN-0123456789abcdefghijklmnop'

function show(error: ApiError, version = '0.3.1-test', logFile?: string) {
  const i18n = makeI18n({ ...texts, 'engine.step_not_reachable.step': 'Finish "{step}" first.' }, 'en')
  const wizard = { catalog: { ...makeCatalog(), version, log_file: logFile } } as unknown as Wizard
  return render(
    <I18nContext.Provider value={i18n}>
      <WizardContext.Provider value={wizard}>
        <ErrorNotice error={error} />
      </WizardContext.Provider>
    </I18nContext.Provider>,
  )
}

afterEach(() => {
  cleanup()
  vi.restoreAllMocks()
})

describe('ErrorNotice', () => {
  it('has no technical text in the page: no status, key, detail or disclosure', () => {
    show(new ApiError(409, 'engine.step_not_reachable.step', `POST /api/goto ${TOKEN}`, { step: 'backup' }))
    const html = document.body.innerHTML
    expect(html).not.toMatch(/409|\/api\/|<details|Technical|engine\.step_not/)
    expect(html).not.toContain(TOKEN)
    expect(screen.getByText(`Finish "${texts['step.backup.title']}" first.`)).toBeTruthy()
  })

  it('copies a plain block: shown text, key, status, route, details, version, time, log file', async () => {
    const write = vi.fn(async () => undefined)
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: write }, configurable: true })
    const err = new ApiError(502, 'test.engine.error.unreachable', 'code unknown_error')
    err.route = 'POST /api/backup/start'
    show(err, '0.3.1-test', '/home/anne/.config/plainhome-ai-connector/plainhome-ai-connector.log')
    expect(screen.getByText(texts['ui.common.copy_hint'])).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: texts['ui.common.copy_details'] }))
    await waitFor(() => expect(write).toHaveBeenCalledTimes(1))
    const block = (write.mock.calls[0] as unknown as [string])[0]
    for (const part of ['No answer from that address', 'test.engine.error.unreachable', '502', 'POST /api/backup/start', 'code unknown_error', '0.3.1-test', '/home/anne/.config/plainhome-ai-connector/plainhome-ai-connector.log']) {
      expect(block).toContain(part)
    }
    expect(block).toMatch(/\d{4}-\d{2}-\d{2}T\d{2}:\d{2}/)
    expect(block.split('\n')).toHaveLength(8)
    expect((await screen.findByRole('status')).textContent).toBe(texts['ui.common.copy_done'])
    // the details themselves are not on the page
    expect(document.body.textContent).not.toContain('unknown_error')
  })

  it('shows no hint about details when there are none', () => {
    show(new ApiError(500, 'error.internal'))
    expect(screen.queryByText(texts['ui.common.copy_hint'])).toBeNull()
  })

  it('says so, and offers the text to copy by hand, when the clipboard fails', async () => {
    Object.defineProperty(navigator, 'clipboard', { value: { writeText: vi.fn(async () => Promise.reject(new Error('no'))) }, configurable: true })
    document.execCommand = vi.fn(() => false)
    show(new ApiError(500, 'error.internal'))
    fireEvent.click(screen.getByRole('button', { name: texts['ui.common.copy_details'] }))
    await waitFor(() => expect(screen.getByRole('status').textContent).toBe(texts['ui.common.copy_failed']))
    expect(screen.getByRole('textbox')).toBeTruthy()
  })
})
