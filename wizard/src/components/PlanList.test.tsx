import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import type { Change } from '../api/types.ts'
import { I18nContext, makeI18n } from '../i18n.ts'
import { texts } from '../test/fixture.ts'
import PlanList from './PlanList.tsx'

afterEach(cleanup)
const row = (assistant_id: string): Change => ({ kind: 'config_file', target: '/x', text: 'test.engine.change.file', params: { assistant: 'A', assistant_id } })

describe('PlanList', () => {
  it('adds "do not choose Log Out" to the ChatGPT settings-file row, and to no other', () => {
    render(
      <I18nContext.Provider value={makeI18n(texts, 'en')}>
        <PlanList changes={[row('codex'), row('claude_code')]} />
      </I18nContext.Provider>,
    )
    expect(screen.getAllByText(texts['ui.assistant.codex.logout_note'])).toHaveLength(1)
  })
})
