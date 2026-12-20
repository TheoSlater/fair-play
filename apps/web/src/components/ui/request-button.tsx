/**
 * Request a track with one round button. The icon morphs to a spinner while
 * the request is sent and to a check once it is queued, then settles back so
 * the track can be requested again.
 */
import { CheckIcon, PlusIcon, QueueIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { useReducedMotion } from "motion/react"
import { useEffect, useRef, useState } from "react"
import { StateTransition } from "@/components/motion/state-transition"
import { Spinner } from "@/components/ui/spinner"
import { useRequestBlock } from "@/hooks/use-playback-policy"
import { useRequestTracks } from "@/hooks/use-request-tracks"
import type { Track } from "@/lib/api/types"

type Phase = "idle" | "sending" | "added"

const ADDED_FOR = 2400

export function RequestButton({ tracks, label, icon = "queue", disabled, unavailable, from, className }: {
  tracks: Track[]
  /** What is being requested, for the accessible name. */
  label: string
  /** The plus reads as "add" beside search results; the queue icon elsewhere. */
  icon?: "plus" | "queue"
  disabled?: boolean
  /** The source is switched off: shown, but it can't be requested. */
  unavailable?: boolean
  /** Folder or album the tracks come from, for the confirmation toast. */
  from?: string
  className?: string
}) {
  const { request } = useRequestTracks()
  const blocked = useRequestBlock(tracks)
  const [phase, setPhase] = useState<Phase>("idle")
  const reduced = useReducedMotion()
  const timer = useRef(0)
  useEffect(() => () => window.clearTimeout(timer.current), [])

  async function send() {
    if (phase !== "idle") return
    setPhase("sending")
    const added = await request(tracks, from)
    setPhase(added ? "added" : "idle")
    if (added) timer.current = window.setTimeout(() => setPhase("idle"), ADDED_FOR)
  }

  const Idle = icon === "plus" ? PlusIcon : QueueIcon
  const glyph = phase === "sending" ? <Spinner aria-hidden="true" role={undefined} aria-label={undefined} className="size-4" />
    : phase === "added" ? <CheckIcon weight="bold" className="size-4" aria-hidden="true" />
      : <Idle weight={icon === "plus" ? "bold" : "regular"} className="size-4.5" aria-hidden="true" />
  const name = unavailable ? `${label} is unavailable to request`
    : phase === "added" ? `Requested ${label}` : `Request ${label}`

  return (
    <button
      type="button"
      aria-label={name}
      title={unavailable ? "Unavailable" : blocked || undefined}
      disabled={disabled || unavailable || Boolean(blocked) || phase === "sending"}
      data-phase={phase}
      onClick={() => void send()}
      className={cn(
        "relative grid size-9 shrink-0 place-items-center overflow-hidden rounded-full bg-foreground/10 text-foreground outline-none",
        "transition-[background-color,color,transform] duration-150 ease-out hover:bg-foreground/18 active:scale-[0.94]",
        "focus-visible:ring-[3px] focus-visible:ring-ring/60 disabled:pointer-events-none disabled:opacity-45",
        "data-[phase=added]:bg-primary/25 data-[phase=added]:text-primary data-[phase=sending]:opacity-100",
        className,
      )}
    >
      <StateTransition stateKey={phase} className="grid place-items-center"
        {...(reduced ? { initial: { opacity: 0 }, animate: { opacity: 1 }, exit: { opacity: 0 } } : {})}>
        {glyph}
      </StateTransition>
    </button>
  )
}
