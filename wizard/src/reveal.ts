// A result that appears below the visible part of the window must come into view,
// or nothing seems to happen after a click. These helpers move it into view
// (smoothly, unless the person asked for less motion) and never take the focus
// away from a field the person is typing in.
import { useEffect, useRef, type RefObject } from 'react'

export function prefersReducedMotion(): boolean {
  try {
    return window.matchMedia?.('(prefers-reduced-motion: reduce)').matches === true
  } catch {
    return false
  }
}

/** Scrolls el just far enough to be seen; does nothing where the browser cannot. */
export function bringIntoView(el: Element | null | undefined): void {
  el?.scrollIntoView?.({ block: 'nearest', behavior: prefersReducedMotion() ? 'auto' : 'smooth' })
}

/** True while the focus is in a place where the person types. */
export function isTyping(): boolean {
  const a = document.activeElement
  if (!a || a === document.body) return false
  if (a instanceof HTMLInputElement) return !['button', 'submit', 'reset', 'checkbox', 'radio', 'range', 'file', 'image'].includes(a.type)
  return a instanceof HTMLTextAreaElement || a instanceof HTMLSelectElement || (a instanceof HTMLElement && a.isContentEditable)
}

/** Returns a ref for the element to show; each time trigger changes to something truthy it is brought into view.
 *  What was already there when the page opened is not news: opening or reloading a page with the work done does not scroll. */
export function useReveal<T extends HTMLElement>(trigger: unknown): RefObject<T | null> {
  const ref = useRef<T>(null)
  const seen = useRef(trigger)
  useEffect(() => {
    if (trigger && trigger !== seen.current) bringIntoView(ref.current)
    seen.current = trigger
  }, [trigger])
  return ref
}
