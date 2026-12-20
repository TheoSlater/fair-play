/**
 * What's playing, at the head of the queue: cover, title, artist and a thin
 * progress bar with how far in it is. Also the coarse clock the queue's start
 * times count from.
 */
import { useEffect, useRef, useState } from "react"
import { ExplicitMark } from "@/components/ui/explicit-mark"
import type { PlayerState } from "@/lib/api/types"
import { PlaybackClock } from "@/lib/playback-clock"
import { clock } from "@/lib/format"
import type { StageModel } from "@/lib/stage"
import { TrackThumb } from "./TrackThumb"

/** Seconds left of the current track, refreshed every 15 seconds; 0 when nothing plays. */
export function useRemaining(player: PlayerState | null): number {
  const [now, setNow] = useState(() => performance.now())
  useEffect(() => {
    const timer = window.setInterval(() => setNow(performance.now()), 15_000)
    return () => window.clearInterval(timer)
  }, [])
  if (!player || player.duration <= 0 || player.status === "stop") return 0
  const read = player.receivedAt ?? now
  const live = player.status === "play" ? Math.max(0, now - read + (player.sampleAgeMs ?? 0)) / 1000 : 0
  return Math.max(0, player.duration - player.seek / 1000 - live)
}


export function QueueNow({ stage, player }: { stage: StageModel; player: PlayerState | null }) {
  const playback = useRef(new PlaybackClock())
  const bar = useRef<HTMLDivElement>(null)
  const label = useRef<HTMLSpanElement>(null)
  const timed = Boolean(player && player.duration > 0 && player.title)

  useEffect(() => {
    if (!player || !timed) return
    playback.current.update(player, player.receivedAt ?? performance.now())
    let frame = 0
    let last = ""
    const paint = (now: number) => {
      const position = playback.current.position(now)
      if (bar.current) bar.current.style.transform = `scaleX(${position / player.duration})`
      const text = clock(position) || "0:00"
      if (text !== last && label.current) { label.current.textContent = text; last = text }
      if (player.status === "play" && !document.hidden) frame = window.setTimeout(() => paint(performance.now()), 500)
    }
    const visible = () => { window.clearTimeout(frame); paint(performance.now()) }
    visible()
    document.addEventListener("visibilitychange", visible)
    return () => { window.clearTimeout(frame); document.removeEventListener("visibilitychange", visible) }
  }, [player, timed])

  if (!stage.title || (stage.kind !== "play" && stage.kind !== "pause" && stage.kind !== "loading")) return null
  const playing = stage.kind === "play" || stage.kind === "loading"
  return (
    <section aria-label="Now playing" className="grid grid-cols-[3.25rem_minmax(0,1fr)] items-center gap-x-3.5 px-6 pt-4 pb-4">
      <TrackThumb title={stage.title} art={stage.art ?? undefined} className="size-13 rounded-[10px] shadow-[0_8px_20px_-8px_oklch(0_0_0/0.7)]" />
      <div className="min-w-0">
        <p className="flex items-center text-xs text-muted-foreground">
          {playing && <span className="playing-wave mr-1.5" data-loading={stage.kind === "loading" || undefined} aria-hidden="true"><i /><i /><i /><i /></span>}
          {stage.kind === "pause" ? "Paused" : "Now playing"}
        </p>
        <p className="flex min-w-0 items-center font-semibold"><span className="truncate">{stage.title}</span>{stage.explicit && <ExplicitMark className="ml-1.5 shrink-0" />}</p>
        <p className="truncate text-sm text-muted-foreground">{stage.artist}</p>
      </div>
      {timed && (
        <div className="col-span-2 mt-3 grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-2.5 text-xs text-muted-foreground tabular-nums">
          <span ref={label} />
          <div className="h-[3px] overflow-hidden rounded-full bg-foreground/12">
            <div ref={bar} className="h-full origin-left rounded-full bg-foreground/70 transition-transform duration-500 ease-linear motion-reduce:transition-none" style={{ transform: "scaleX(0)" }} />
          </div>
          <span>{clock(player?.duration ?? 0)}</span>
        </div>
      )}
    </section>
  )
}
