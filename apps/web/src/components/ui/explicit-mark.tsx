import { cn } from "cn"

/** The small "E" beside an explicit track's title. Sized by its own font size. */
export function ExplicitMark({ className }: { className?: string }) {
  return (
    <span role="img" aria-label="Explicit" title="Explicit"
      className={cn("inline-flex size-[1.25em] shrink-0 items-center justify-center rounded-[0.25em] bg-current/15 align-middle font-sans text-[0.75em] leading-none font-semibold tracking-normal", className)}>
      <span aria-hidden="true" className="text-[0.8em] opacity-85">E</span>
    </span>
  )
}
