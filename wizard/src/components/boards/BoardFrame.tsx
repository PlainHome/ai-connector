// The frame around one board. A board is drawn at a fixed width and scaled to fit the space it
// has, so it never runs past the page. It is a picture: it has a name from the catalogue and its
// inside is hidden from screen readers.
import { useLayoutEffect, useRef, useState, type ReactNode } from 'react'

const DESIGN_WIDTH = 1100

export default function BoardFrame({ label, children, maxScale = 1 }: { label: string; children: ReactNode; maxScale?: number }) {
  const outer = useRef<HTMLDivElement>(null)
  const inner = useRef<HTMLDivElement>(null)
  const [fit, setFit] = useState<{ scale: number; height?: number }>({ scale: 1 })

  useLayoutEffect(() => {
    const o = outer.current
    const i = inner.current
    if (!o || !i) return
    const measure = () => {
      const w = o.clientWidth
      if (!w) return
      const scale = Math.min(maxScale, w / DESIGN_WIDTH)
      setFit({ scale, height: i.offsetHeight * scale })
    }
    measure()
    if (typeof ResizeObserver === 'undefined') return
    // Both the room it has and the height of the board itself can change (a longer text in another
    // language wraps, a font arrives late).
    const ro = new ResizeObserver(measure)
    ro.observe(o)
    ro.observe(i)
    return () => ro.disconnect()
  }, [maxScale])

  return (
    <div ref={outer} className="bd-wrap" role="img" aria-label={label} style={fit.height ? { height: fit.height } : undefined}>
      <div ref={inner} className="bd-inner" aria-hidden="true" style={{ transform: `scale(${fit.scale})` }}>
        {children}
      </div>
    </div>
  )
}
