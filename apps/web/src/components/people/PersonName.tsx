/**
 * A display name as everyone sees it: guests carry the guest mark; a signed-in
 * person whose display name isn't their real name shows the real one on hover
 * or focus, so a joke name never hides who chose something.
 */
import { cn } from "cn"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { Person } from "@/lib/api/types"
import { PersonAvatar, personNote } from "./PersonAvatar"

export function PersonName({ person, label, className }: { person: Person; label?: string; className?: string }) {
  const shown = label ?? person.name
  const content = (
    <>
      <PersonAvatar person={person} className="size-4" />
      <span className="truncate">{shown}</span>
      <span className="sr-only">{personNote(person)}</span>
    </>
  )
  const real = !person.guest && person.fullName && person.fullName !== shown ? person.fullName : ""
  if (!real) return <span className={cn("inline-flex min-w-0 items-center gap-1.5", className)}>{content}</span>
  return (
    <Tooltip>
      <TooltipTrigger
        render={<span tabIndex={0} />}
        className={cn("inline-flex min-w-0 cursor-default items-center gap-1.5 rounded-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50", className)}
      >
        {content}
      </TooltipTrigger>
      <TooltipContent>{real}</TooltipContent>
    </Tooltip>
  )
}
