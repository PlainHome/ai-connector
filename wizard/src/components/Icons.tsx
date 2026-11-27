// Inline SVG icons. Decorative unless given a label; stroke follows currentColor.
import type { ReactNode } from 'react'

interface IconProps {
  className?: string
  /** Accessible name; without it the icon is hidden from assistive tech. */
  label?: string
}

function Svg({ className, label, children }: IconProps & { children: ReactNode }) {
  return (
    <svg
      className={`icon${className ? ` ${className}` : ''}`}
      viewBox="0 0 24 24"
      width="20"
      height="20"
      fill="none"
      stroke="currentColor"
      strokeWidth="1.8"
      strokeLinecap="round"
      strokeLinejoin="round"
      role={label ? 'img' : undefined}
      aria-label={label}
      aria-hidden={label ? undefined : true}
      focusable="false"
    >
      {children}
    </svg>
  )
}

export const Check = (p: IconProps) => <Svg {...p}><path d="M5 12.5l4.5 4.5L19 7.5" /></Svg>
export const Cross = (p: IconProps) => <Svg {...p}><path d="M6 6l12 12M18 6L6 18" /></Svg>
export const Back = (p: IconProps) => <Svg {...p} className={`flip ${p.className ?? ''}`}><path d="M14.5 6l-6 6 6 6" /></Svg>
export const External = (p: IconProps) => (
  <Svg {...p} className={`flip ${p.className ?? ''}`}><path d="M14 4h6v6M20 4l-9 9M18 14v5a1 1 0 0 1-1 1H5a1 1 0 0 1-1-1V7a1 1 0 0 1 1-1h5" /></Svg>
)
export const Alert = (p: IconProps) => (
  <Svg {...p}><path d="M12 3.5L2.8 19.5h18.4z" /><path d="M12 10v4.5M12 17.2v.1" /></Svg>
)
export const Info = (p: IconProps) => (
  <Svg {...p}><circle cx="12" cy="12" r="9" /><path d="M12 11v5.5M12 7.8v.1" /></Svg>
)
export const House = (p: IconProps) => (
  <Svg {...p}><path d="M3.5 11L12 4l8.5 7" /><path d="M5.5 9.5V20h13V9.5" /><path d="M10 20v-5.5h4V20" /></Svg>
)
export const Key = (p: IconProps) => (
  <Svg {...p}><circle cx="8" cy="15" r="4" /><path d="M11 12l8.5-8.5M16 7l2.5 2.5M14 9l2 2" /></Svg>
)
export const Plug = (p: IconProps) => (
  <Svg {...p}><path d="M9 3v5M15 3v5M6.5 8h11v3a5.5 5.5 0 0 1-11 0zM12 16.5V21" /></Svg>
)
export const Narrow = (p: IconProps) => (
  <Svg {...p}><path d="M4 5h16l-6 7.5V19l-4 1.5v-8z" /></Svg>
)
export const Eye = (p: IconProps) => (
  <Svg {...p}><path d="M2.5 12S6 5.5 12 5.5 21.5 12 21.5 12 18 18.5 12 18.5 2.5 12 2.5 12z" /><circle cx="12" cy="12" r="3" /></Svg>
)
export const FileIcon = (p: IconProps) => (
  <Svg {...p}><path d="M14 3H6.5A1.5 1.5 0 0 0 5 4.5v15A1.5 1.5 0 0 0 6.5 21h11a1.5 1.5 0 0 0 1.5-1.5V8z" /><path d="M14 3v5h5M8.5 13h7M8.5 16.5h5" /></Svg>
)
export const Shield = (p: IconProps) => (
  <Svg {...p}><path d="M12 3l7.5 3v5.5c0 4.5-3.2 8-7.5 9.5-4.3-1.5-7.5-5-7.5-9.5V6z" /><path d="M8.8 12l2.3 2.3 4.2-4.6" /></Svg>
)
export const Refresh = (p: IconProps) => (
  <Svg {...p}><path d="M20 11a8 8 0 0 0-14.5-4.5M4 4v4h4M4 13a8 8 0 0 0 14.5 4.5M20 20v-4h-4" /></Svg>
)
export const Undo = (p: IconProps) => (
  <Svg {...p}><path d="M9 14L4 9l5-5" /><path d="M4 9h10.5a5.5 5.5 0 0 1 0 11H11" /></Svg>
)
export const Cloud = (p: IconProps) => (
  <Svg {...p}><path d="M7 18.5h10.5a4 4 0 0 0 .5-8 6 6 0 0 0-11.6 1.3A3.4 3.4 0 0 0 7 18.5z" /></Svg>
)
export const Archive = (p: IconProps) => (
  <Svg {...p}><rect x="3.5" y="4" width="17" height="4.5" rx="1" /><path d="M5 8.5V19a1 1 0 0 0 1 1h12a1 1 0 0 0 1-1V8.5M10 12.5h4" /></Svg>
)
export const Spark = (p: IconProps) => (
  <Svg {...p}><path d="M12 3v4M12 17v4M3 12h4M17 12h4M6 6l2.5 2.5M15.5 15.5L18 18M6 18l2.5-2.5M15.5 8.5L18 6" /></Svg>
)
export const Download = (p: IconProps) => (
  <Svg {...p}><path d="M12 4v11M7 10.5l5 5 5-5M4.5 19.5h15" /></Svg>
)
export const Globe = (p: IconProps) => (
  <Svg {...p}><circle cx="12" cy="12" r="9" /><path d="M3 12h18M12 3c2.5 2.5 3.8 5.5 3.8 9s-1.3 6.5-3.8 9c-2.5-2.5-3.8-5.5-3.8-9S9.5 5.5 12 3z" /></Svg>
)
export const Power = (p: IconProps) => (
  <Svg {...p}><path d="M12 3.5v8M7 6.3a7.5 7.5 0 1 0 10 0" /></Svg>
)

/** A small spinning ring; still when the user prefers reduced motion. */
export const Spinner = (p: IconProps) => (
  <Svg {...p} className={`spin ${p.className ?? ''}`}><path d="M12 3.5a8.5 8.5 0 1 1-8.5 8.5" /></Svg>
)
