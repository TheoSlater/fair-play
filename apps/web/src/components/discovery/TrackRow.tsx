import { PlusIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import type { ReactNode } from "react"
import { ServiceIcon } from "@/components/brand/service-icon"
import { TrackThumb } from "@/components/queue/TrackThumb"
import { Button } from "@/components/ui/button"
import { clock } from "@/lib/format"
import type { Track } from "@/lib/api/types"
import { ExplicitMark } from "@/components/ui/explicit-mark"

interface TrackRowProps {
  track: Track
  /** A checkbox or other leading control (collections, playlists). */
  leading?: ReactNode
  /** Replaces the add button (e.g. "Added", "Unavailable"). */
  trailing?: ReactNode
  showSource?: boolean
  onAdd?: (track: Track) => void
  /** Extra controls before the add button (add to library). */
  extra?: ReactNode
  adding?: boolean
  className?: string
}

export function TrackRow({ track, leading, trailing, extra, showSource = true, onAdd, adding, className }: TrackRowProps) {
  return (
    <li className={cn("grid items-center gap-3 py-1.5", leading ? "grid-cols-[1.5rem_3rem_minmax(0,1fr)_auto]" : "grid-cols-[3rem_minmax(0,1fr)_auto]", className)}>
      {leading}
      <TrackThumb title={track.title} art={track.art} />
      <div className="min-w-0">
        <p className="flex min-w-0 items-center gap-1.5 text-base"><span className="truncate">{track.title}</span>{track.explicit && <ExplicitMark />}</p>
        <p className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground">
          <span className="truncate">{track.artist || track.album || "Unknown artist"}</span>
          {showSource && (
            <span className="flex shrink-0 items-center gap-1 text-xs"><ServiceIcon service={track.service} className="size-3.5" />{track.source}</span>
          )}
        </p>
      </div>
      <div className="flex items-center gap-2">
        <span className="text-sm text-muted-foreground tabular-nums">{clock(track.duration)}</span>
        {extra}
        {trailing ?? (onAdd && (
          <Button variant="player" size="icon" aria-label={`Add ${track.title} to the queue`} disabled={adding} onClick={() => onAdd(track)}>
            <PlusIcon />
          </Button>
        ))}
      </div>
    </li>
  )
}
