/**
 * Between tracks Volumio can report nothing playing, stopped, or starting
 * before the next track metadata arrives. While the jukebox is on, that gap
 * holds the last real stage for a few seconds instead of flashing an empty
 * player; if nothing starts by then, the gap is real and shows.
 */
import { useEffect, useState } from "react"
import type { PlayerState } from "@/lib/api/types"
import type { StageModel } from "@/lib/stage"

export const GAP_HOLD = 3000

interface Shown { stage: StageModel; player: PlayerState | null }

export function useSteadyStage(stage: StageModel, player: PlayerState | null, jukeboxOn: boolean): Shown {
  const gap = jukeboxOn && (stage.kind === "idle" || stage.kind === "stop" || stage.kind === "loading")
  const [last, setLast] = useState<Shown>({ stage, player })
  const [expired, setExpired] = useState(false)
  // Remember the latest real stage; a new one also ends any expired hold.
  if (!gap && (last.stage !== stage || last.player !== player)) setLast({ stage, player })
  if (!gap && expired) setExpired(false)
  useEffect(() => {
    if (!gap) return
    const timer = window.setTimeout(() => setExpired(true), GAP_HOLD)
    return () => window.clearTimeout(timer)
  }, [gap])
  const holding = gap && !expired && last.stage.kind !== "idle" && Boolean(last.stage.title)
  return holding ? last : { stage, player }
}
