/** A person's face: their Google photo, their real initial, or the guest mark. */
import { UserCircleDashedIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { useState } from "react"
import type { Person } from "@/lib/api/types"

type Face = Pick<Person, "name" | "guest" | "avatar" | "fullName">

export function PersonAvatar({ person, className }: { person: Face; className?: string }) {
  const [broken, setBroken] = useState("")
  if (person.guest) {
    return <UserCircleDashedIcon aria-hidden="true" className={cn("size-5 shrink-0 text-muted-foreground", className)} />
  }
  if (person.avatar && broken !== person.avatar) {
    return (
      <img
        src={person.avatar}
        alt=""
        draggable={false}
        onError={() => setBroken(person.avatar)}
        className={cn("size-5 shrink-0 rounded-full object-cover outline outline-1 -outline-offset-1 outline-foreground/10", className)}
      />
    )
  }
  return (
    // The initial is drawn by CSS so it never joins the surrounding text (copying a row, reading textContent).
    <span
      aria-hidden="true"
      data-initial={Array.from((person.fullName || person.name).trim())[0] ?? "?"}
      className={cn("grid size-5 shrink-0 place-items-center rounded-full bg-primary/15 text-[0.6875rem] font-semibold text-primary uppercase before:content-[attr(data-initial)]", className)}
    />
  )
}

/** "(guest)" or the real name, for screen readers, after a display name. */
export function personNote(person: Pick<Person, "name" | "guest" | "fullName">): string {
  if (person.guest) return " (guest)"
  return person.fullName && person.fullName !== person.name ? ` (${person.fullName})` : ""
}
