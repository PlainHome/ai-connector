import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { afterEach } from 'vitest'
import App from '../App.tsx'
import type { ApiClient } from '../api/client.ts'

// Vitest runs without globals, so Testing Library cannot clean up by itself.
// Before cleaning up, no text on screen may still hold an unfilled {placeholder}.
afterEach(() => {
  const left = document.body.textContent?.match(/\{[A-Za-z0-9_]+\}/g)
  cleanup()
  if (left) throw new Error(`unfilled placeholder on screen: ${left.join(', ')}`)
})

/** Renders the whole wizard against a fake client and waits for the step heading. */
export async function renderApp(client: ApiClient) {
  const r = render(<App client={client} />)
  const heading = await screen.findByRole('heading', { level: 1 })
  return { ...r, heading }
}

/** Opens every fold on the page (and the folds inside them), so what is behind "Details" can be looked at. */
export function openFolds() {
  for (let i = 0; i < 5; i++) {
    const closed = document.querySelectorAll<HTMLButtonElement>('#main button.fold-btn[aria-expanded="false"]')
    if (closed.length === 0) return
    for (const b of closed) fireEvent.click(b)
  }
}
