// The colour theme sits on the root element: "system" sets nothing, so the
// computer's own light or dark setting decides (tokens.css); "light" and "dark"
// set data-theme. The choice itself is kept by the engine, like the language.
import type { Theme } from './api/types.ts'

export function applyTheme(theme: Theme | undefined, root: HTMLElement = document.documentElement): void {
  if (theme === 'light' || theme === 'dark') root.setAttribute('data-theme', theme)
  else root.removeAttribute('data-theme')
}
