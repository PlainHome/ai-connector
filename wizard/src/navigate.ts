// Leaving the wizard for Home Assistant's sign-in page; a module so tests can replace it.
import { safeUrl } from './url.ts'

/** Navigates this tab; returns false (and stays) for anything but http(s). */
export function navigate(url: string): boolean {
  const safe = safeUrl(url)
  if (!safe) return false
  window.location.assign(safe)
  return true
}
