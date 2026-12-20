/**
 * The developer console's live feeds: the trace stream (server-sent events
 * read over fetch, so the session token goes in a header) and the figures,
 * polled every two seconds. Both run only while the console is open.
 */
import { useQuery } from "@tanstack/react-query"
import { useEffect, useState, useSyncExternalStore } from "react"
import { getSessionToken } from "@/lib/api/identity"
import { request } from "@/lib/api/client"
import { parseDevStats, parseTrace, type TraceEvent } from "./model"

const KEEP = 800

export interface TraceState { events: TraceEvent[]; connected: boolean; paused: boolean; held: number }

/** The events the console has seen, newest last, and who's listening for new ones. */
export class TraceStore {
  events: TraceEvent[] = []
  connected = false
  paused = false
  held = 0
  private state: TraceState = { events: [], connected: false, paused: false, held: 0 }
  private views = new Set<() => void>()
  private live = new Set<(e: TraceEvent) => void>()

  subscribe = (fn: () => void) => { this.views.add(fn); return () => { this.views.delete(fn) } }
  /** Each new event as it arrives, paused or not (the map keeps moving). */
  onEvent(fn: (e: TraceEvent) => void) { this.live.add(fn); return () => { this.live.delete(fn) } }
  snapshot = () => this.state

  private notify() {
    const events = this.paused ? this.state.events : this.events
    this.state = { events, connected: this.connected, paused: this.paused, held: this.held }
    for (const fn of this.views) fn()
  }

  add(list: TraceEvent[], announce: boolean) {
    // A start only moves the map; its end is the event that's kept.
    const starts = list.filter((e) => e.phase === "start")
    if (starts.length) {
      if (announce) for (const e of starts) for (const fn of this.live) fn(e)
      list = list.filter((e) => e.phase !== "start")
    }
    const seen = this.events.at(-1)?.id ?? 0
    const fresh = list.filter((e) => e.id > seen)
    if (!fresh.length) return
    this.events = [...this.events, ...fresh].slice(-KEEP)
    if (this.paused) this.held += fresh.length
    if (announce) for (const e of fresh) for (const fn of this.live) fn(e)
    this.notify()
  }

  setConnected(connected: boolean) {
    if (this.connected === connected) return
    this.connected = connected
    this.notify()
  }

  setPaused(paused: boolean) {
    this.paused = paused
    if (!paused) this.held = 0
    this.state = { ...this.state, events: this.events }
    this.notify()
  }
}

/** Splits a server-sent event stream into named events. */
function frames(buffer: string): { events: { name: string; data: string }[]; rest: string } {
  const parts = buffer.split("\n\n")
  const rest = parts.pop() ?? ""
  const events = parts.flatMap((part) => {
    let name = "message", data = ""
    for (const line of part.split("\n")) {
      if (line.startsWith("event: ")) name = line.slice(7)
      else if (line.startsWith("data: ")) data += line.slice(6)
    }
    return data ? [{ name, data }] : []
  })
  return { events, rest }
}

async function stream(store: TraceStore, signal: AbortSignal) {
  const token = getSessionToken()
  const response = await fetch("/api/dev/events", { headers: token ? { Authorization: token } : {}, cache: "no-store", signal })
  if (!response.ok || !response.body) throw new Error(`stream ${response.status}`)
  store.setConnected(true)
  const reader = response.body.pipeThrough(new TextDecoderStream()).getReader()
  let buffer = ""
  for (;;) {
    const { value, done } = await reader.read()
    if (done) break
    const parsed = frames(buffer + value)
    buffer = parsed.rest
    for (const { name, data } of parsed.events) {
      try {
        const json: unknown = JSON.parse(data)
        if (name === "backlog" && Array.isArray(json)) store.add(json.map(parseTrace).filter((e) => e !== null), false)
        else if (name === "trace") { const e = parseTrace(json); if (e) store.add([e], true) }
      } catch { /* a malformed frame is skipped */ }
    }
  }
}

/** Streams trace events into a store while open, reconnecting after a drop. */
export function useTraceStream(open: boolean): TraceStore {
  const [store] = useState(() => new TraceStore())
  useEffect(() => {
    if (!open) return
    const controller = new AbortController()
    let wait = 1000
    let timer: ReturnType<typeof setTimeout> | undefined
    const connect = () => {
      stream(store, controller.signal)
        .then(() => { wait = 1000 })
        .catch(() => { wait = Math.min(wait * 2, 15000) })
        .finally(() => {
          store.setConnected(false)
          if (!controller.signal.aborted) timer = setTimeout(connect, wait)
        })
    }
    connect()
    return () => { controller.abort(); clearTimeout(timer) }
  }, [open, store])
  return store
}

export function useTraceState(store: TraceStore): TraceState {
  return useSyncExternalStore(store.subscribe, store.snapshot)
}

export function useDevStats(open: boolean) {
  return useQuery({
    queryKey: ["dev-stats"],
    queryFn: ({ signal }) => request("/api/dev/stats", parseDevStats, { signal }),
    enabled: open,
    refetchInterval: 2000,
    retry: false,
  })
}
