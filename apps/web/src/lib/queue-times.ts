/**
 * When each queued track should start: what's left of the current track plus
 * every playable track ahead of it. Held tracks (their source is switched off)
 * wait, so they add nothing. Some sources don't say how long a track is; those
 * count as the median known length, and every time after one is approximate.
 */
import type { QueueEntry } from "@/lib/api/types"

export interface StartTime {
  seconds: number
  /** A track ahead had no length, so this is an estimate. */
  approx: boolean
}

const FALLBACK = 210

/** The median of the known lengths, or 3½ minutes when none are known. */
export function typicalLength(queue: QueueEntry[]): number {
  const known = queue.map((entry) => entry.track.duration).filter((seconds) => seconds > 0).sort((a, b) => a - b)
  return known.length ? known[Math.floor(known.length / 2)] : FALLBACK
}

export function startTimes(queue: QueueEntry[], held: (entry: QueueEntry) => boolean, remaining: number): (StartTime | null)[] {
  const typical = typicalLength(queue)
  let at = Math.max(0, remaining)
  let approx = false
  return queue.map((entry) => {
    if (held(entry)) return null
    const start = { seconds: at, approx }
    if (entry.track.duration > 0) at += entry.track.duration
    else { at += typical; approx = true }
    return start
  })
}

/** Total playable music in the queue, in seconds, estimating unknown lengths. */
export function queueLength(queue: QueueEntry[], held: (entry: QueueEntry) => boolean): StartTime {
  const typical = typicalLength(queue)
  let seconds = 0
  let approx = false
  for (const entry of queue) {
    if (held(entry)) continue
    if (entry.track.duration > 0) seconds += entry.track.duration
    else { seconds += typical; approx = true }
  }
  return { seconds, approx }
}

export const minutes = (seconds: number): number => Math.max(1, Math.round(seconds / 60))

/** "in 4 min", "in ~4 min" when estimated, or "next" within the minute. */
export function startsIn({ seconds, approx }: StartTime): string {
  if (seconds < 45 && !approx) return "next"
  return `in ${approx ? "~" : ""}${duration(seconds)}`
}

/** "52 min" or "1 hr 12 min". */
export function duration(seconds: number): string {
  const total = minutes(seconds)
  if (total < 60) return `${total} min`
  const hours = Math.floor(total / 60)
  const rest = total % 60
  return rest ? `${hours} hr ${rest} min` : `${hours} hr`
}
