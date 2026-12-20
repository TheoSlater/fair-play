/**
 * Events grouped by what caused them. The server gives every event the trace
 * of its cause (a person's request, a health check, a push from Volumio); one
 * group is one cause and everything it led to. Groups that repeat the same
 * steps (the health check every 15 seconds) fold into one row with a count.
 */
import type { TraceEvent, TraceKind } from "./model"

export interface TraceGroup {
  /** Stable while the group is on screen: its newest occurrence's trace. */
  key: string
  /** The event that names it: the request, or the first thing that happened. */
  root: TraceEvent
  /** The newest occurrence's events, by start time. */
  events: TraceEvent[]
  kinds: TraceKind[]
  start: number
  end: number
  /** How many times these same steps happened; 1 when they didn't repeat. */
  repeats: number
  /** When each occurrence started, newest first. */
  times: number[]
}

/** Events that arrive this soon after a group's last one, with no trace of their own, join it. */
const JOIN_SECONDS = 0.25

/** When it began: a request or call when it was sent, a message (whose time is a round trip) when it arrived. */
const startOf = (e: TraceEvent) => (e.phase === "end" || e.from === "browsers" ? e.at - (e.ms ?? 0) / 1000 : e.at)

/** The step a group is named after: a person's request, a health check, else the earliest. */
function rootOf(events: TraceEvent[]): TraceEvent {
  return events.find((e) => e.from === "browsers")
    ?? events.find((e) => e.from === e.to)
    ?? events.reduce((first, e) => (startOf(e) < startOf(first) ? e : first))
}

/** Labels without their numbers, so "pushQueue 4 items" repeats "pushQueue 5 items". */
const shape = (label: string) => label.replace(/\d+(\.\d+)?/g, "#")

function signature(events: TraceEvent[], root: TraceEvent): string {
  const steps = [...new Set(events.map((e) => `${e.from}>${e.to}:${shape(e.label)}`))].sort()
  return `${root.person}|${shape(root.label)}|${steps.join(",")}`
}

/** Groups oldest-first events into causes, newest first, folding repeats. */
export function groupEvents(events: TraceEvent[]): TraceGroup[] {
  const byTrace = new Map<string, TraceEvent[]>()
  const order: TraceEvent[][] = []
  let last: TraceEvent[] | undefined
  for (const e of events) {
    let group = e.trace ? byTrace.get(e.trace) : undefined
    if (!group && !e.trace && last && e.at - (last.at(-1)?.at ?? 0) <= JOIN_SECONDS) group = last
    if (!group) {
      group = []
      order.push(group)
      if (e.trace) byTrace.set(e.trace, group)
    }
    group.push(e)
    last = group
  }

  const rows: TraceGroup[] = []
  const bySignature = new Map<string, TraceGroup>()
  for (let i = order.length - 1; i >= 0; i--) {
    const list = order[i].slice().sort((a, b) => startOf(a) - startOf(b))
    const root = rootOf(list)
    const start = Math.min(...list.map(startOf))
    const sig = signature(list, root)
    const seen = bySignature.get(sig)
    if (seen) {
      seen.repeats++
      seen.times.push(start)
      continue
    }
    const row: TraceGroup = {
      key: list[0].trace || `e${list[0].id}`,
      root, events: list, kinds: [...new Set(list.map((e) => e.kind))],
      start, end: Math.max(...list.map((e) => e.at)), repeats: 1, times: [start],
    }
    bySignature.set(sig, row)
    rows.push(row)
  }
  return rows
}

/** The usual gap between repeats, in seconds, or null for fewer than three. */
export function interval(times: number[]): number | null {
  if (times.length < 3) return null
  const gaps = times.slice(1).map((t, i) => times[i] - t).sort((a, b) => a - b)
  return gaps[Math.floor(gaps.length / 2)]
}
