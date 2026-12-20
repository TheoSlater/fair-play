/**
 * The whole system on a dot grid you can pan and zoom. Each person has their
 * own lane into Fair Play; every lane has an outgoing track and a return
 * track. A request's dot travels out when it starts and waits at the far end
 * (the box shows it's busy) until the answer travels back; one-way messages
 * (a socket emit, a state push, a publish) travel once. Clicking a box or a
 * person picks it: unrelated lanes dim and the events list follows.
 */
import { useEffect, useMemo, useRef, useState, type PointerEvent as ReactPointerEvent, type RefObject } from "react"
import { useReducedMotion } from "motion/react"
import { MinusIcon, PlusIcon, CornersOutIcon } from "@phosphor-icons/react"
import { Button } from "@/components/ui/button"
import { KIND_COLOR, KIND_NAME, STATE_NAMES, type DevStats, type TraceEvent, type TraceKind } from "./model"
import { hops, layout, nodeOf, personId, track, TILE_H, type Hop, type Lane } from "./map-layout"
import type { TraceStore } from "./use-dev"

const TRACK = 3
const MAX_DOTS = 80
const HOT_MS = 900

const PLUGINS = [["spop", "Spotify", "spotify"], ["tidal", "Tidal", "tidal"], ["ytmusic", "YouTube Music", "ytmusic"], ["soundcloud", "SoundCloud", "soundcloud"]] as const

const STATE_LABEL: Record<string, string> = { queue: "Queue", player: "Player", connection: "Volumio", likesRevision: "Likes" }
const obj = (v: unknown): Record<string, unknown> => (typeof v === "object" && v !== null && !Array.isArray(v) ? v as Record<string, unknown> : {})

/** One line for a live state field, from the server's shortened copy. */
export function describeState(key: string, value: unknown): string {
  const v = obj(value)
  switch (key) {
    case "queue": {
      const waiting = typeof obj(v.queue).count === "number" ? obj(v.queue).count as number : 0
      const mode = typeof obj(v.playback).mode === "string" ? obj(v.playback).mode as string : ""
      return `${waiting} waiting${mode ? `, ${STATE_NAMES[mode] ?? mode}` : ""}`
    }
    case "player": {
      const status = typeof v.status === "string" ? v.status : ""
      const title = typeof v.title === "string" ? v.title : ""
      return [status, title].filter(Boolean).join(", ") || "Nothing"
    }
    case "connection": return v.connected === true ? "Connected" : "Disconnected"
    case "likesRevision": return typeof value === "number" ? `Revision ${value}` : "–"
  }
  if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") return String(value)
  return `${Object.keys(v).length} fields`
}

function flash(el: Element | null | undefined, color: string, ms = HOT_MS) {
  if (!(el instanceof SVGElement)) return
  el.style.setProperty("--hot", color)
  el.dataset.hot = "true"
  clearTimeout(flash.timers.get(el))
  flash.timers.set(el, setTimeout(() => { delete el.dataset.hot }, ms))
}
flash.timers = new WeakMap<Element, ReturnType<typeof setTimeout>>()

const short = (text: string, n = 30) => (text.length > n ? text.slice(0, n - 1) + "…" : text)

interface Props {
  store: TraceStore
  stats: DevStats | undefined
  people: string[]
  selected: string | null
  onSelect: (node: string | null) => void
}

export function SystemMap({ store, stats, people, selected, onSelect }: Props) {
  const reduced = useReducedMotion()
  // What the server has published since the console opened, over the last figures read.
  const [published, setPublished] = useState<Record<string, unknown>>({})
  // The API's busiest endpoints over the last minute, with their counts.
  const [endpoints, setEndpoints] = useState<[string, number][]>([])
  const state = useMemo(() => ({ ...stats?.live, ...published }), [stats?.live, published])
  const tiles = Object.keys(state).sort()
  const map = useMemo(() => layout(people, tiles.length), [people, tiles.length])
  const lanes = useMemo(() => new Map(map.lanes.map((l) => [l.key, l])), [map])

  const svg = useRef<SVGSVGElement>(null)
  const refs = useRef({
    node: new Map<string, SVGGElement>(), out: new Map<string, SVGPathElement>(), back: new Map<string, SVGPathElement>(),
    tile: new Map<string, SVGGElement>(), chip: new Map<string, SVGGElement>(), act: new Map<string, SVGTextElement>(),
    count: new Map<string, SVGTextElement>(), hits: new Map<string, number[]>(), acts: new Map<string, ReturnType<typeof setTimeout>>(),
    paths: new Map<string, number[]>(),
    busy: new Map<number, { node: string; hops: Hop[]; at: number }>(), dots: 0,
  })

  // Keep the newest layout where the event handler can see it without re-subscribing.
  const lanesRef = useRef(lanes)
  useEffect(() => { lanesRef.current = lanes }, [lanes])

  useEffect(() => {
    const r = refs.current
    const layer = svg.current?.querySelector<SVGGElement>("[data-dots]")
    const activity = (node: string, text: string) => {
      const el = r.act.get(node)
      if (!el) return
      el.textContent = short(text)
      clearTimeout(r.acts.get(node))
      r.acts.set(node, setTimeout(() => { el.textContent = "" }, 2400))
    }
    const setBusy = (node: string, change: number) => {
      const el = r.node.get(node)
      if (!el) return
      const n = Math.max(0, Number(el.dataset.busy ?? 0) + change)
      if (n) el.dataset.busy = String(n)
      else delete el.dataset.busy
    }
    const endOf = (hop: Hop) => { const lane = lanesRef.current.get(hop.lane); return lane ? (hop.out ? lane.to : lane.from) : "" }
    const startOf = (hop: Hop) => { const lane = lanesRef.current.get(hop.lane); return lane ? (hop.out ? lane.from : lane.to) : "" }

    /** Sends one dot along each hop in turn, lighting what it passes. */
    const travel = (route: Hop[], color: string, done?: () => void) => {
      if (!route.length) { done?.(); return }
      const [hop, ...rest] = route
      // Out travels the outgoing track from the lane's start; back, the return track from its end.
      const path = (hop.out ? r.out : r.back).get(hop.lane)
      const animate = path && layer && !reduced && !document.hidden && r.dots < MAX_DOTS
      flash(path, color)
      flash(r.node.get(startOf(hop)), color)
      if (!animate) { flash(r.node.get(endOf(hop)), color); travel(rest, color, done); return }
      const length = path.getTotalLength()
      const dot = document.createElementNS("http://www.w3.org/2000/svg", "circle")
      dot.setAttribute("r", "4.5")
      dot.setAttribute("fill", color)
      dot.classList.add("dev-dot")
      dot.style.color = color
      layer.append(dot)
      r.dots++
      const duration = Math.min(650, 200 + length * 0.75)
      const begin = performance.now()
      const step = (now: number) => {
        const t = Math.min(1, (now - begin) / duration), eased = 1 - Math.pow(1 - t, 3)
        const p = path.getPointAtLength((hop.out ? eased : 1 - eased) * length)
        dot.setAttribute("cx", String(p.x))
        dot.setAttribute("cy", String(p.y))
        if (t < 1) { requestAnimationFrame(step); return }
        dot.remove()
        r.dots--
        flash(r.node.get(endOf(hop)), color)
        travel(rest, color, done)
      }
      requestAnimationFrame(step)
    }
    const back = (route: Hop[]) => route.slice().reverse().map((h) => ({ lane: h.lane, out: !h.out }))

    const off = store.onEvent((e: TraceEvent) => {
      const color = KIND_COLOR[e.kind]
      const route = hops(e, lanesRef.current)
      const from = e.from === "browsers" ? personId(e.person) : e.from === "live" && e.to === "browser" ? "state" : nodeOf(e.from)
      const hits = r.hits.get(from) ?? []
      hits.push(Date.now())
      r.hits.set(from, hits)
      const where = route.length ? endOf(route.at(-1) as Hop) : nodeOf(e.to)
      activity(where === "gw" || from.startsWith("p:") ? "gw" : from, (e.person && e.from === "browsers" ? e.person + ": " : "") + e.label.replace(/^\d{3} /, ""))

      if (e.from === "browsers" && e.phase !== "start") {
        const path = typeof e.detail.path === "string" ? e.detail.path : ""
        const method = typeof e.detail.method === "string" ? e.detail.method : ""
        if (path) { const key = `${method} ${path}`; r.paths.set(key, [...(r.paths.get(key) ?? []), Date.now()]) }
      }
      if (e.phase === "start") {
        travel(route, color, () => { if (r.busy.has(e.span)) setBusy(where, 1) })
        r.busy.set(e.span, { node: where, hops: route, at: Date.now() })
        return
      }
      if (e.phase === "end" && e.span) {
        const started = r.busy.get(e.span)
        if (started) {
          r.busy.delete(e.span)
          setBusy(started.node, -1)
          travel(back(started.hops), color)
          return
        }
        travel(route, color, () => travel(back(route), color)) // started before the console opened
        return
      }
      if (!route.length) { flash(r.node.get(nodeOf(e.from)), color); return }
      travel(route, color)
      const published = obj(e.detail.state)
      if (e.from === "engine" && e.to === "live" && Object.keys(published).length) {
        setPublished((previous) => ({ ...previous, ...published }))
        for (const key of Object.keys(published)) flash(r.tile.get(key), color, 1600)
      }
      const plugin = typeof e.detail.plugin === "string" ? e.detail.plugin : ""
      if (plugin) flash(r.chip.get(plugin), color, 1400)
    })
    const tick = setInterval(() => {
      const now = Date.now()
      for (const [node, el] of r.count) {
        const recent = (r.hits.get(node) ?? []).filter((t) => now - t < 60000)
        r.hits.set(node, recent)
        el.textContent = recent.length ? `${recent.length}/min` : ""
      }
      // A start whose end never came (the console missed it) stops looking busy after a minute.
      for (const [span, b] of r.busy) if (now - b.at > 60000) { r.busy.delete(span); setBusy(b.node, -1) }
      const tally: [string, number][] = []
      for (const [key, times] of r.paths) {
        const recent = times.filter((t) => now - t < 60000)
        if (recent.length) { r.paths.set(key, recent); tally.push([key, recent.length]) } else r.paths.delete(key)
      }
      tally.sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
      const next = JSON.stringify(tally)
      setEndpoints((previous) => (JSON.stringify(previous) === next ? previous : tally))
    }, 2000)
    return () => { off(); clearInterval(tick) }
  }, [store, reduced])

  const camera = useCamera(svg, map.bounds)

  const meta = useMemo(() => {
    const m: Record<string, string> = {}
    if (!stats) return m
    m.engine = STATE_NAMES[stats.engine.mode] ?? stats.engine.mode
    m.search = `${stats.slots.holders.length} of ${stats.slots.total} slots in use`
    m.gw = `${stats.traffic.inPerSec.toFixed(1)} requests/s`
    m.state = `${stats.browsers} ${stats.browsers === 1 ? "browser" : "browsers"} following`
    m.volumio = stats.volumio.connected ? "Socket connected" : "Disconnected"
    m.db = "SQLite"
    const left = stats.matching.filter((s) => s.on).reduce((n, s) => n + s.total - s.matched - s.missed, 0)
    m.matcher = left ? `${left} left to check` : "Up to date"
    const status = (w: typeof stats.profiles, off: string, provider: string) =>
      !w.configured ? off : w.coolingUntil && w.coolingUntil > stats.serverTime ? `Paused by ${provider}` : w.due ? `${w.due} left to read` : "Up to date"
    m.profiles = status(stats.profiles, "TIDAL not set up", "TIDAL")
    m.features = status(stats.features, "Turned off", "ReccoBeats")
    return m
  }, [stats])
  const on = new Set(stats?.matching.filter((s) => s.on).map((s) => s.source))
  const viewing = new Set(stats?.viewers.map((name) => name || "Someone"))

  const related = useMemo(() => {
    if (!selected) return null
    const nodes = new Set([selected]), lanesOn = new Set<string>()
    for (const l of map.lanes) if (l.from === selected || l.to === selected) { lanesOn.add(l.key); nodes.add(l.from); nodes.add(l.to) }
    return { nodes, lanes: lanesOn }
  }, [selected, map])

  const pick = (id: string) => onSelect(selected === id ? null : id)

  return (
    <figure className="dev-map relative m-0 grid gap-3">
      <figcaption className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
        <h3 className="text-[0.9375rem] font-semibold">Live system</h3>
        <ul className="flex flex-wrap gap-x-3 gap-y-1 text-xs text-muted-foreground">
          {(Object.keys(KIND_NAME) as TraceKind[]).map((kind) => (
            <li key={kind} className="flex items-center gap-1.5">
              <svg className="size-2" aria-hidden="true"><circle cx="4" cy="4" r="4" fill={KIND_COLOR[kind]} /></svg>{KIND_NAME[kind]}
            </li>
          ))}
        </ul>
      </figcaption>
      <div className="relative overflow-hidden rounded-2xl bg-black/20">
        <svg
          ref={(el) => { svg.current = el; if (el) el.style.aspectRatio = `${map.bounds.w} / ${map.bounds.h}` }} role="group" aria-label="Fair Play and everything it talks to. Drag to move, pinch or Control-scroll to zoom."
          className="block h-auto max-h-[44rem] w-full touch-none select-none"
          onPointerDown={camera.down} onPointerMove={camera.move} onPointerUp={camera.up} onPointerCancel={camera.up}
          onDoubleClick={(event) => { if (event.target === event.currentTarget || (event.target as Element).classList.contains("dev-grid")) camera.fit() }}
          onClick={(event) => { if (!camera.dragged() && (event.target as Element).classList.contains("dev-grid")) onSelect(null) }}
        >
          <defs>
            <pattern id="dev-dots" width={24} height={24} patternUnits="userSpaceOnUse">
              <circle cx={12} cy={12} r={1.1} className="dev-grid-dot" />
            </pattern>
          </defs>
          <rect className="dev-grid" x={-3000} y={-3000} width={8000} height={8000} fill="url(#dev-dots)" />
          <rect className="dev-frame" x={map.frame.x} y={map.frame.y} width={map.frame.w} height={map.frame.h} rx={22} />
          <text className="dev-frame-label" x={map.frame.x + 14} y={map.frame.y + 20}>{map.frame.label}</text>

          <g>
            {map.lanes.map((lane) => (
              <LaneTracks key={lane.key} lane={lane} dim={related !== null && !related.lanes.has(lane.key)}
                out={(el) => { if (el) refs.current.out.set(lane.key, el); else refs.current.out.delete(lane.key) }}
                back={(el) => { if (el) refs.current.back.set(lane.key, el); else refs.current.back.delete(lane.key) }}
                title={`${map.nodes[lane.from]?.label ?? lane.from} and ${map.nodes[lane.to]?.label ?? lane.to}`} />
            ))}
          </g>

          {Object.entries(map.nodes).map(([id, n]) => {
            const person = id.startsWith("p:")
            const dim = related !== null && !related.nodes.has(id)
            return (
              <g key={id} className="dev-node" data-person={person || undefined} data-dim={dim || undefined} data-selected={selected === id || undefined}
                data-away={person && stats && !viewing.has(n.label) ? "true" : undefined}
                role="button" tabIndex={0} aria-pressed={selected === id} aria-label={n.label}
                onClick={(event) => { event.stopPropagation(); if (!camera.dragged()) pick(id) }}
                onKeyDown={(event) => { if (event.key === "Enter" || event.key === " ") { event.preventDefault(); pick(id) } }}
                ref={(el) => { if (el) refs.current.node.set(id, el); else refs.current.node.delete(id) }}>
                <rect className="dev-box" x={n.x} y={n.y} width={n.w} height={n.h} rx={n.small ? 9 : 14} />
                {person && <circle className="dev-avatar" cx={n.x + 22} cy={n.y + n.h / 2} r={9} />}
                {person && <text className="dev-initial" x={n.x + 22} y={n.y + n.h / 2 + 4} textAnchor="middle">{n.label.charAt(0).toUpperCase()}</text>}
                <text x={person ? n.x + 40 : n.x + 12} y={n.small ? n.y + 18.5 : person ? n.y + 19 : n.y + 21}>{short(n.label, 18)}</text>
                {!n.small && !person && <text className="dev-meta" x={n.x + 12} y={n.y + 37}>{meta[id] ?? ""}</text>}
                {person && <text className="dev-meta" x={n.x + 40} y={n.y + 34}>{stats && viewing.has(n.label) ? "Following live" : "Recent"}</text>}
                <text className="dev-count" x={n.x + n.w - 10} y={n.y + (n.small ? 18.5 : 21)} textAnchor="end" ref={(el) => { if (el) refs.current.count.set(id, el) }} />
                {!person && <text className="dev-act" x={n.small ? n.x + 120 : n.x + 12} y={n.small ? n.y + 18.5 : id === "gw" || id === "state" || id === "volumio" ? n.y + n.h - 12 : n.y + n.h + 15}
                  ref={(el) => { if (el) refs.current.act.set(id, el) }} />}
                <circle className="dev-busy" cx={n.x + n.w - 8} cy={n.y + 8} r={4} />
                {id === "volumio" && PLUGINS.map(([plugin, label, source], i) => (
                  <g key={plugin} className="dev-chip" data-off={stats && !on.has(source) ? "true" : undefined} ref={(el) => { if (el) refs.current.chip.set(plugin, el) }}>
                    <rect x={n.x + 12 + (i % 2) * 112} y={n.y + 56 + Math.floor(i / 2) * 38} width={104} height={30} rx={9} />
                    <text x={n.x + 24 + (i % 2) * 112} y={n.y + 75.5 + Math.floor(i / 2) * 38}>{label}</text>
                  </g>
                ))}
                {id === "gw" && endpoints.slice(0, Math.max(0, Math.floor((n.h - 84) / 22))).map(([key, count], i) => (
                  <g key={key} className="dev-endpoint">
                    <text className="dev-endpoint-path" x={n.x + 12} y={n.y + 66 + i * 22}>{short(key.replace(" /api/", " "), 19)}</text>
                    <text className="dev-endpoint-count" x={n.x + n.w - 12} y={n.y + 66 + i * 22} textAnchor="end">{count}</text>
                  </g>
                ))}
                {id === "state" && tiles.map((key, i) => (
                  <g key={key} className="dev-tile" ref={(el) => { if (el) refs.current.tile.set(key, el); else refs.current.tile.delete(key) }}>
                    <rect x={n.x + 10} y={n.y + 44 + i * TILE_H} width={n.w - 20} height={TILE_H - 6} rx={8} />
                    <text className="dev-tile-key" x={n.x + 20} y={n.y + 62 + i * TILE_H}>{STATE_LABEL[key] ?? key}</text>
                    <text className="dev-tile-value" x={n.x + n.w - 20} y={n.y + 62 + i * TILE_H} textAnchor="end">{short(describeState(key, state[key]), 21)}</text>
                  </g>
                ))}
              </g>
            )
          })}
          <g data-dots="" />
        </svg>
        <div className="absolute right-3 bottom-3 flex gap-1">
          <Button variant="glass" size="icon-sm" aria-label="Zoom in" onClick={() => camera.zoom(1.25)}><PlusIcon /></Button>
          <Button variant="glass" size="icon-sm" aria-label="Zoom out" onClick={() => camera.zoom(0.8)}><MinusIcon /></Button>
          <Button variant="glass" size="icon-sm" aria-label="Fit the map" onClick={camera.fit}><CornersOutIcon /></Button>
        </div>
      </div>
    </figure>
  )
}

function LaneTracks({ lane, dim, out, back, title }: { lane: Lane; dim: boolean; out: (el: SVGPathElement | null) => void; back: (el: SVGPathElement | null) => void; title: string }) {
  const d = useMemo(() => [track(lane.points, -TRACK), track(lane.points, TRACK), track(lane.points, 0)], [lane])
  return (
    <g className="dev-lane" data-dim={dim || undefined}>
      <path className="dev-track" d={d[0]} ref={out} />
      <path className="dev-track dev-track-back" d={d[1]} ref={back} />
      <path className="dev-lane-hit" d={d[2]}><title>{title}</title></path>
    </g>
  )
}

/** The map's view: drag to pan, pinch or Control/Command-scroll to zoom, fit to see it all. */
function useCamera(svg: RefObject<SVGSVGElement | null>, bounds: { x: number; y: number; w: number; h: number }) {
  const view = useRef({ ...bounds })
  const fitted = useRef(true)
  const drag = useRef<{ id: number; x: number; y: number; vx: number; vy: number; moved: boolean } | null>(null)
  const lastDrag = useRef(false)
  const limits = useRef(bounds)

  const apply = (el: SVGSVGElement | null) => {
    const v = view.current
    el?.setAttribute("viewBox", `${v.x} ${v.y} ${v.w} ${v.h}`)
  }
  const zoomAt = (el: SVGSVGElement | null, factor: number, cx?: number, cy?: number) => {
    const v = view.current
    const w = Math.min(limits.current.w * 3, Math.max(240, v.w / factor)), h = (w / v.w) * v.h
    const px = cx ?? v.x + v.w / 2, py = cy ?? v.y + v.h / 2
    view.current = { x: px - ((px - v.x) * w) / v.w, y: py - ((py - v.y) * h) / v.h, w, h }
    fitted.current = false
    apply(el)
  }

  // Stay fitted as people come and go, until someone moves the view.
  useEffect(() => {
    limits.current = bounds
    if (!fitted.current) return
    view.current = { ...bounds }
    svg.current?.setAttribute("viewBox", `${bounds.x} ${bounds.y} ${bounds.w} ${bounds.h}`)
  }, [bounds, svg])

  useEffect(() => {
    const el = svg.current
    if (!el) return
    const wheel = (event: WheelEvent) => {
      if (!event.ctrlKey && !event.metaKey) return // plain scrolling scrolls the page
      event.preventDefault()
      const point = el.createSVGPoint()
      point.x = event.clientX
      point.y = event.clientY
      const at = point.matrixTransform(el.getScreenCTM()?.inverse())
      const v = view.current
      const w = Math.min(limits.current.w * 3, Math.max(240, v.w / Math.exp(-event.deltaY * 0.01))), h = (w / v.w) * v.h
      view.current = { x: at.x - ((at.x - v.x) * w) / v.w, y: at.y - ((at.y - v.y) * h) / v.h, w, h }
      fitted.current = false
      el.setAttribute("viewBox", `${view.current.x} ${view.current.y} ${w} ${h}`)
    }
    el.addEventListener("wheel", wheel, { passive: false })
    return () => el.removeEventListener("wheel", wheel)
  }, [svg])

  return {
    fit: () => { view.current = { ...limits.current }; fitted.current = true; apply(svg.current) },
    zoom: (factor: number) => zoomAt(svg.current, factor),
    dragged: () => lastDrag.current,
    down: (event: ReactPointerEvent<SVGSVGElement>) => {
      if (event.button !== 0) return
      drag.current = { id: event.pointerId, x: event.clientX, y: event.clientY, vx: view.current.x, vy: view.current.y, moved: false }
      lastDrag.current = false
    },
    move: (event: ReactPointerEvent<SVGSVGElement>) => {
      const d = drag.current
      if (!d || d.id !== event.pointerId) return
      const dx = event.clientX - d.x, dy = event.clientY - d.y
      if (!d.moved && Math.hypot(dx, dy) < 4) return
      if (!d.moved) { d.moved = true; event.currentTarget.setPointerCapture(event.pointerId) }
      const rect = event.currentTarget.getBoundingClientRect()
      const k = Math.max(view.current.w / rect.width, view.current.h / rect.height)
      view.current = { ...view.current, x: d.vx - dx * k, y: d.vy - dy * k }
      fitted.current = false
      apply(event.currentTarget)
    },
    up: (event: ReactPointerEvent<SVGSVGElement>) => {
      const d = drag.current
      if (!d || d.id !== event.pointerId) return
      lastDrag.current = d.moved
      drag.current = null
    },
  }
}
