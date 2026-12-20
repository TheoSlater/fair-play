/** The Fair Play mark: a play button inside an open ring. Drawn in currentColor, so it follows the room's ink. */
import { cn } from "cn"

export function FairPlayMark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 512 512" fill="none" aria-hidden="true" focusable="false" className={cn("size-6 shrink-0", className)}>
      <circle
        cx="256"
        cy="256"
        r="145"
        stroke="currentColor"
        strokeWidth="24"
        strokeLinecap="round"
        strokeDasharray="355.31 100.22"
        transform="rotate(154.8 256 256)"
      />
      <circle cx="358.53" cy="153.47" r="18" fill="currentColor" />
      <circle cx="153.47" cy="358.53" r="18" fill="currentColor" />
      {/* Filled play triangle with rounded corners */}
      <path
        d="M -32 -64 L 84 0 L -32 64 Z"
        transform="translate(248 256)"
        fill="currentColor"
        stroke="currentColor"
        strokeWidth="12"
        strokeLinejoin="round"
        strokeLinecap="round"
      />
    </svg>
  )
}
