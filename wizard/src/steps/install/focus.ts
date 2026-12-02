// After a move inside the install step, focus goes to the new page's heading and the page shows from its
// top (a screen reader announces the page, and the warning at the top is met). Not on the first render.
import { useEffect } from 'react'

/** Marks the heading that takes the focus; the heading also needs tabIndex={-1}. */
export const PAGE_HEADING_ATTR = 'data-page-heading'

export function useFocusOnMove(key: string, moved: { current: boolean }) {
  useEffect(() => {
    if (!moved.current) return
    const heading = document.querySelector<HTMLElement>(`[${PAGE_HEADING_ATTR}]`)
    if (!heading) return
    heading.focus({ preventScroll: true })
    const top = document.querySelector('h1') ?? heading
    top.scrollIntoView?.({ block: 'start' })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [key])
}
