// The one gate for every URL the wizard opens or links to: absolute http(s)
// only. Anything else (javascript:, data:, relative, empty) is refused, so a
// buggy or hostile server cannot run code through a link.
export function safeUrl(raw: string | undefined | null): string | null {
  if (!raw) return null
  const t = raw.trim()
  let u: URL
  try {
    u = new URL(t)
  } catch {
    return null
  }
  if (u.protocol !== 'http:' && u.protocol !== 'https:') return null
  return u.href === `${t}/` ? t : u.href
}

/** Both are http(s) URLs with the same scheme, host and port. */
export function sameOrigin(a: string | undefined | null, b: string | undefined | null): boolean {
  const x = safeUrl(a)
  const y = safeUrl(b)
  return !!x && !!y && new URL(x).origin === new URL(y).origin
}
