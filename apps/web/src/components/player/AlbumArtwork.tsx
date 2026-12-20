/**
 * The cover. Four states, swapped with StateTransition:
 *   art       the cover, mounted only once loaded and decoded (see useArtwork)
 *   skeleton  the next cover is slow to arrive: a shimmer in the current
 *             (previous track's) colours, while the title and artist are
 *             already up to date beside it
 *   none      no artwork: a wordless sleeve (the title is beside it already)
 *   idle      nothing on the speakers: the dot-matrix display, breathing
 * A poll that repeats the same artwork changes nothing.
 */
import { DiscIcon } from "@phosphor-icons/react"
import { IdleMatrix } from "@/components/motion/idle-matrix"
import { StateTransition } from "@/components/motion/state-transition"
import type { ArtworkState } from "@/hooks/use-artwork"

const COVER_IN = { opacity: 0, scale: 0.94, filter: "blur(6px)" }
const COVER_OUT = { opacity: 0, scale: 0.97, filter: "blur(6px)" }
const COVER_TRANSITION = { type: "spring", duration: 0.5, bounce: 0 } as const

export function AlbumArtwork({ artwork, idle = false }: { artwork: ArtworkState; idle?: boolean }) {
  const { shown, status } = artwork
  // Keep the current cover while a new one loads; show a skeleton only when
  // there is no decoded cover to display yet.
  const state = idle ? "idle" : status === "loading" && !shown ? "skeleton" : shown ? `art:${shown}` : "none"
  return (
    <figure
      className="album-art-shape relative aspect-square size-full overflow-hidden shadow-[0_32px_80px_-24px_oklch(0_0_0/0.55)] data-idle:shadow-none"
      data-idle={idle || undefined}
      data-status={status}
      aria-busy={status === "loading" || undefined}
    >
      <StateTransition
        stateKey={state}
        stackClassName="absolute inset-0 size-full"
        className={state === "idle" ? "size-full" : "album-art-shape size-full overflow-hidden ring-1 ring-foreground/8"}
        initial={COVER_IN}
        animate={{ opacity: 1, scale: 1, filter: "blur(0px)" }}
        exit={COVER_OUT}
        transition={COVER_TRANSITION}
      >
        {state === "idle" ? (
          <IdleMatrix cols={17} rows={17} className="size-full" />
        ) : state === "skeleton" ? (
          <div className="artwork-skeleton size-full bg-card" role="img" aria-label="Loading the cover" />
        ) : shown ? (
          <img src={shown} alt="" width={600} height={600} decoding="async" className="size-full object-cover" />
        ) : (
          <div className="grid size-full place-items-center bg-gradient-to-br from-secondary to-card text-muted-foreground">
            <DiscIcon className="size-1/4 opacity-60" weight="thin" aria-hidden="true" />
          </div>
        )}
      </StateTransition>
    </figure>
  )
}
