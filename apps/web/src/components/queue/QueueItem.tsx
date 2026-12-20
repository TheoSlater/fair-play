/**
 * One queued track: artwork, title and artist, when it should start, and who
 * asked for it. Rows are absolutely placed by the panel (`y`), so a reorder is
 * a CSS transform transition and only rows on screen are mounted. Your own
 * rows are tinted, can be removed, and lift by their artwork; the panel drives
 * the drag through the grip's pointer events.
 */
import { DotsSixVerticalIcon, XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { forwardRef, type PointerEvent } from "react"
import { ServiceIcon } from "@/components/brand/service-icon"
import { PersonAvatar, personNote } from "@/components/people/PersonAvatar"
import { Button } from "@/components/ui/button"
import { ExplicitMark } from "@/components/ui/explicit-mark"
import { Tooltip, TooltipContent, TooltipTrigger } from "@/components/ui/tooltip"
import type { Person, QueueEntry } from "@/lib/api/types"
import { sourceName } from "@/lib/format"
import { startsIn, type StartTime } from "@/lib/queue-times"
import { TrackThumb } from "./TrackThumb"

export interface GripHandlers {
  /** The rest of the drag is heard on the window, so it always ends. */
  onPointerDown: (event: PointerEvent<HTMLButtonElement>) => void
}

interface QueueItemProps {
  entry: QueueEntry
  /** The requester; absent from an older server, when the entry's name is all there is. */
  who?: Person
  position: number
  /** Top of the row within the list, in pixels. */
  y: number
  mine: boolean
  /** Its source's account is switched off, so it waits. */
  held?: boolean
  /** When it should start; null when held. */
  startsAt: StartTime | null
  /** Your rows next to each other share a softer corner. */
  joinTop?: boolean
  joinBottom?: boolean
  dragging?: boolean
  /** Played once, after a moved row settles into its new place. */
  landed?: boolean
  removing: boolean
  onRemove: (entry: QueueEntry) => void
  reorderable?: boolean
  reorderDisabled?: boolean
  grip?: GripHandlers
  onMove?: (step: -1 | 1) => void
}

export const QueueItem = forwardRef<HTMLLIElement, QueueItemProps>(function QueueItem({
  entry, who, position, y, mine, held, startsAt, joinTop, joinBottom, dragging, landed,
  removing, onRemove, reorderable, reorderDisabled, grip, onMove,
}, ref) {
  const { track } = entry
  const person = who ?? { name: entry.name, guest: false, fullName: "", avatar: "" }
  const source = track.source || sourceName(track.service)
  const place: React.CSSProperties & Record<"--y", string> = { "--y": `${y}px` }

  return (
    <li
      ref={ref}
      style={place}
      aria-posinset={position}
      data-request-id={entry.id}
      data-mine={mine || undefined}
      data-held={held || undefined}
      data-join-top={joinTop || undefined}
      data-join-bottom={joinBottom || undefined}
      data-dragging={dragging || undefined}
      data-landed={landed || undefined}
      className={cn(
        "queue-row group/item grid grid-cols-[2.75rem_minmax(0,1fr)_auto_2rem] items-center gap-x-3",
        mine ? "bg-primary/13 hover:bg-primary/18" : "hover:bg-foreground/7 group-data-sorting/list:opacity-40",
        "data-dragging:bg-primary/22 data-dragging:shadow-[0_18px_40px_-12px_oklch(0_0_0/0.7)] data-dragging:backdrop-blur-xl",
        "data-held:opacity-45",
      )}
    >
      {reorderable ? (
        <button
          type="button"
          aria-label={`Reorder ${track.title}`}
          aria-describedby="queue-reorder-help"
          disabled={reorderDisabled}
          className="group/grip relative size-11 cursor-grab touch-none rounded-[var(--art-radius)] outline-none focus-visible:ring-[3px] focus-visible:ring-ring/60 active:cursor-grabbing"
          {...grip}
          onKeyDown={(event) => {
            if (event.key === "ArrowUp" || event.key === "ArrowDown") {
              event.preventDefault()
              onMove?.(event.key === "ArrowUp" ? -1 : 1)
            }
          }}
        >
          <TrackThumb title={track.title} art={track.art} className="size-11 rounded-[var(--art-radius)]" />
          <span aria-hidden="true" className="absolute inset-0 grid place-items-center rounded-[var(--art-radius)] bg-black/45 text-white opacity-0 transition-opacity duration-150 group-hover/item:opacity-100 group-focus-visible/grip:opacity-100 group-data-dragging/item:opacity-100 [@media(hover:none)]:opacity-70">
            <DotsSixVerticalIcon weight="bold" className="size-5" />
          </span>
        </button>
      ) : <TrackThumb title={track.title} art={track.art} className="size-11 rounded-[var(--art-radius)]" />}
      <div className="min-w-0">
        <p className="flex min-w-0 items-center gap-1.5 text-sm font-medium"><span className="truncate">{track.title}</span>{track.explicit && <ExplicitMark />}</p>
        <p className="flex min-w-0 items-center gap-1.5 text-[0.8125rem] text-muted-foreground">
          <ServiceIcon service={track.service} className="size-3.5 shrink-0" />
          <span className="truncate">{track.artist || track.source}</span>
          <span className="sr-only">, {source}</span>
          {held && <span className="shrink-0 rounded-full bg-foreground/10 px-1.5 text-[0.6875rem] leading-[1.125rem]">{source} is off</span>}
        </p>
      </div>
      <span className={cn("text-[0.8125rem] whitespace-nowrap tabular-nums", mine ? "text-primary" : "text-muted-foreground")}>
        {startsAt !== null && startsIn(startsAt)}
      </span>
      <span className="sr-only">, requested by {mine ? "you" : `${person.name}${personNote(person)}`}</span>
      {mine ? (
        <Button variant="ghost" size="icon-sm" className="-mr-1 text-muted-foreground hover:text-foreground" aria-label={`Remove ${track.title} from the queue`} disabled={removing || dragging} onClick={() => onRemove(entry)}>
          <XIcon />
        </Button>
      ) : (
        <Tooltip>
          <TooltipTrigger render={<span />} className="grid size-8 place-items-center">
            <PersonAvatar person={person} className="size-6 text-xs" />
          </TooltipTrigger>
          <TooltipContent>{person.fullName && person.fullName !== person.name ? `${person.name} (${person.fullName})` : person.name}</TooltipContent>
        </Tooltip>
      )}
    </li>
  )
})
