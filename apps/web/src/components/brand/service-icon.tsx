/** Streaming service marks, simplified to one colour so they sit in the ink system. Decorative: names are always written beside them. */
import { cn } from "cn"
import type { ReactElement } from "react"
import { catalogueIcon } from "@/lib/services"

const MARKS: Record<string, ReactElement> = {
  // Catalogue icons, chosen in its settings.
  note: <path d="M9 17.5V6l10-2v11.5M9 17.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0zM19 15.5a2.5 2.5 0 1 1-5 0 2.5 2.5 0 0 1 5 0zM9 9.5l10-2" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinejoin="round" />,
  mic: <><rect x="9" y="3" width="6" height="11" rx="3" fill="none" stroke="currentColor" strokeWidth="1.8" /><path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" /></>,
  disc: <><circle cx="12" cy="12" r="9.2" fill="none" stroke="currentColor" strokeWidth="1.8" /><circle cx="12" cy="12" r="2.4" fill="currentColor" /></>,
  wave: <path d="M3 12h2M7 8v8M11 5v14M15 9v6M19 7v10M21 12h0" fill="none" stroke="currentColor" strokeWidth="1.8" strokeLinecap="round" />,
  radio: <><path d="M8.5 15.5a5 5 0 0 1 0-7M15.5 8.5a5 5 0 0 1 0 7M5.6 18.4a9 9 0 0 1 0-12.8M18.4 5.6a9 9 0 0 1 0 12.8" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" /><circle cx="12" cy="12" r="1.8" fill="currentColor" /></>,
  branch: <><path d="M6 5v14M18 5v2c0 5-12 5-12 10" fill="none" stroke="currentColor" strokeWidth="1.8" /><circle cx="6" cy="5" r="2" fill="currentColor" /><circle cx="6" cy="19" r="2" fill="currentColor" /><circle cx="18" cy="5" r="2" fill="currentColor" /></>,
  tidal: <path d="M6 6.5 9 9.5 6 12.5 3 9.5zM12 6.5l3 3-3 3-3-3zM18 6.5l3 3-3 3-3-3zM12 12.5l3 3-3 3-3-3z" fill="currentColor" />,
  ytmusic: (
    <>
      <circle cx="12" cy="12" r="9.2" fill="none" stroke="currentColor" strokeWidth="1.8" />
      <circle cx="12" cy="12" r="5" fill="none" stroke="currentColor" strokeWidth="1.4" />
      <path d="M10.6 9.6v4.8l3.9-2.4z" fill="currentColor" />
    </>
  ),
  soundcloud: (
    <>
      <path d="M2.5 13v3M5 11.5V16M7.5 10.5V16" stroke="currentColor" strokeWidth="1.5" strokeLinecap="round" />
      <path d="M10 16V8.4a5.2 5.2 0 0 1 9.6 2.6A2.6 2.6 0 0 1 19.4 16z" fill="currentColor" />
    </>
  ),
  spotify: (
    <>
      <circle cx="12" cy="12" r="9.2" fill="none" stroke="currentColor" strokeWidth="1.8" />
      <path d="M7.2 9.6c3.3-1 6.9-.7 9.8 1M7.8 12.7c2.7-.8 5.5-.5 7.8.8M8.4 15.6c2.1-.6 4.2-.4 6 .6" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" />
    </>
  ),
  volumio: (
    <>
      <circle cx="12" cy="12" r="8" fill="none" stroke="currentColor" strokeWidth="1.8" />
      <circle cx="12" cy="12" r="2.2" fill="currentColor" />
    </>
  ),
}

const ALIASES: Record<string, string> = { tidalconnect: "tidal", spop: "spotify" }

export function ServiceIcon({ service, className }: { service: string; className?: string }) {
  const mark = MARKS[catalogueIcon(service) ?? ALIASES[service] ?? service] ?? MARKS.volumio
  return (
    <svg viewBox="0 0 24 24" aria-hidden="true" focusable="false" className={cn("size-4 shrink-0", className)}>
      {mark}
    </svg>
  )
}
