/**
 * Where everything sits on the live system map, and which lanes a trace event
 * travels. The map is laid out on a 24px grid: people on the left, Fair Play
 * in the middle (its doorway, then the engine, state and storage, then the
 * background workers), Volumio and the outside services on the right.
 *
 * Every lane has two tracks: requests and messages travel out along one,
 * answers come back along the other.
 */
import type { TraceEvent } from "./model"

export interface Box { x: number; y: number; w: number; h: number; label: string; small?: boolean }
export interface Lane { key: string; from: string; to: string; points: [number, number][] }
/** One leg of a journey: a lane, travelled from its start (out) or its end (back). */
export interface Hop { lane: string; out: boolean }

export const TILE_H = 34
const PERSON_TOP = 52, PERSON_STEP = 64, PERSON_H = 44

export interface Layout {
  nodes: Record<string, Box>
  lanes: Lane[]
  people: string[]
  bounds: { x: number; y: number; w: number; h: number }
  frame: Box
}

export const personId = (name: string) => `p:${name || "Someone"}`

/** The map for these people and this many state tiles. */
export function layout(people: string[], tiles: number): Layout {
  const stateY = 232, stateH = 48 + Math.max(tiles, 1) * TILE_H + 18
  const dbY = stateY + stateH + 24, dbCy = dbY + 28
  // The profile worker sits under library sync; its lane meets the database
  // below every other worker's, so no lanes cross.
  const profilesY = Math.max(472, dbY + 30)
  const featuresY = profilesY + 80
  const bottom = Math.max(dbY + 56, featuresY + 56, PERSON_TOP + people.length * PERSON_STEP)
  const nodes: Record<string, Box> = {
    gw: { x: 264, y: 40, w: 168, h: bottom - 40, label: "API" },
    engine: { x: 504, y: 40, w: 192, h: 64, label: "Engine" },
    search: { x: 504, y: 136, w: 192, h: 64, label: "Search" },
    state: { x: 504, y: stateY, w: 192, h: stateH, label: "Live state" },
    db: { x: 504, y: dbY, w: 192, h: 56, label: "Database" },
    matcher: { x: 768, y: 232, w: 192, h: 56, label: "Matcher" },
    tagger: { x: 768, y: 312, w: 192, h: 56, label: "Genre tagger" },
    sync: { x: 768, y: 392, w: 192, h: 56, label: "Library sync" },
    profiles: { x: 768, y: profilesY, w: 192, h: 56, label: "Recording profiles" },
    features: { x: 768, y: featuresY, w: 192, h: 56, label: "Audio features" },
    volumio: { x: 1032, y: 40, w: 240, h: 168, label: "Volumio" },
    google: { x: 1032, y: -64, w: 240, h: 28, label: "Google sign-in", small: true },
    art: { x: 1032, y: -24, w: 240, h: 28, label: "Artwork hosts", small: true },
    discogs: { x: 1032, y: 240, w: 240, h: 28, label: "Discogs", small: true },
    listenbrainz: { x: 1032, y: 276, w: 240, h: 28, label: "ListenBrainz", small: true },
    lastfm: { x: 1032, y: 312, w: 240, h: 28, label: "Last.fm", small: true },
    merge: { x: 1032, y: 392, w: 240, h: 28, label: "Merge Conflict", small: true },
    tidal: { x: 1032, y: profilesY + 14, w: 240, h: 28, label: "TIDAL", small: true },
    reccobeats: { x: 1032, y: featuresY + 14, w: 240, h: 28, label: "ReccoBeats", small: true },
  }
  const lanes: Lane[] = []
  const lane = (from: string, to: string, points: [number, number][]) => lanes.push({ key: `${from}|${to}`, from, to, points })
  people.forEach((name, i) => {
    const id = personId(name)
    const y = PERSON_TOP + i * PERSON_STEP
    nodes[id] = { x: 0, y, w: 168, h: PERSON_H, label: name || "Someone" }
    lane(id, "gw", [[168, y + PERSON_H / 2], [264, y + PERSON_H / 2]])
  })
  lane("gw", "engine", [[432, 72], [504, 72]])
  lane("gw", "search", [[432, 168], [504, 168]])
  lane("state", "gw", [[504, stateY + 20], [432, stateY + 20]])
  lane("gw", "db", [[432, dbCy + 8], [504, dbCy + 8]])
  lane("engine", "state", [[504, 92], [488, 92], [488, stateY + 40], [504, stateY + 40]])
  lane("engine", "db", [[504, 100], [472, 100], [472, dbCy - 8], [504, dbCy - 8]])
  lane("gw", "art", [[400, 40], [400, -10], [1032, -10]])
  lane("gw", "google", [[416, 40], [416, -50], [1032, -50]])
  lane("engine", "volumio", [[696, 72], [1032, 72]])
  lane("search", "volumio", [[696, 168], [1032, 168]])
  lane("matcher", "search", [[768, 248], [720, 248], [720, 188], [696, 188]])
  lane("matcher", "volumio", [[960, 252], [1000, 252], [1000, 192], [1032, 192]])
  lane("matcher", "db", [[768, 272], [736, 272], [736, dbY + 14], [696, dbY + 14]])
  lane("tagger", "db", [[768, 352], [748, 352], [748, dbY + 28], [696, dbY + 28]])
  lane("sync", "db", [[768, 432], [760, 432], [760, dbY + 42], [696, dbY + 42]])
  lane("tagger", "discogs", [[960, 332], [1008, 332], [1008, 254], [1032, 254]])
  lane("tagger", "listenbrainz", [[960, 340], [1016, 340], [1016, 290], [1032, 290]])
  lane("tagger", "lastfm", [[960, 348], [1024, 348], [1024, 326], [1032, 326]])
  lane("sync", "merge", [[960, 420], [1012, 420], [1012, 406], [1032, 406]])
  const meet = dbY + 50
  lane("profiles", "db", profilesY + 20 === meet
    ? [[768, meet], [696, meet]]
    : [[768, profilesY + 20], [764, profilesY + 20], [764, meet], [696, meet]])
  lane("profiles", "tidal", [[960, profilesY + 28], [1032, profilesY + 28]])
  // Below the profiles lane, entering the database box lower still.
  lane("features", "db", [[768, featuresY + 20], [756, featuresY + 20], [756, meet + 4], [696, meet + 4]])
  lane("features", "reccobeats", [[960, featuresY + 28], [1032, featuresY + 28]])
  const top = -88, h = bottom + 48 - top
  return {
    nodes, lanes, people,
    frame: { x: 240, y: 12, w: 744, h: bottom + 12, label: "Fair Play, on the Pi" },
    bounds: { x: -24, y: top, w: 1320, h },
  }
}

/** Two tracks either side of a lane's line, with rounded corners. */
export function track(points: [number, number][], offset: number, radius = 8): string {
  const shifted = points.map(([x, y], i) => {
    const prev = points[i - 1], next = points[i + 1]
    let dx = 0, dy = 0
    for (const [a, b] of [[prev, points[i]], [points[i], next]] as const) {
      if (!a || !b) continue
      const len = Math.hypot(b[0] - a[0], b[1] - a[1]) || 1
      const nx = -(b[1] - a[1]) / len, ny = (b[0] - a[0]) / len
      if (Math.abs(nx) > 0.5) dx = nx * offset
      if (Math.abs(ny) > 0.5) dy = ny * offset
    }
    return [x + dx, y + dy] as [number, number]
  })
  let d = `M${shifted[0][0]} ${shifted[0][1]}`
  for (let i = 1; i < shifted.length; i++) {
    const [x, y] = shifted[i]
    const next = shifted[i + 1]
    if (!next) { d += ` L${x} ${y}`; break }
    const [px, py] = shifted[i - 1]
    const inLen = Math.hypot(x - px, y - py), outLen = Math.hypot(next[0] - x, next[1] - y)
    const r = Math.min(radius, inLen / 2, outLen / 2)
    const ax = x - ((x - px) / inLen) * r, ay = y - ((y - py) / inLen) * r
    const bx = x + ((next[0] - x) / outLen) * r, by = y + ((next[1] - y) / outLen) * r
    d += ` L${ax} ${ay} Q${x} ${y} ${bx} ${by}`
  }
  return d
}

/** Where a request to this API path goes inside Fair Play, when nothing else reports it. */
function inside(path: string): string | null {
  if (/^\/api\/(search|browse)/.test(path)) return "search"
  if (/^\/api\/(player|playback|volume|request|vibes|skip)/.test(path)) return "engine"
  if (/^\/api\/art/.test(path)) return null // the call out to the artwork host shows itself
  return "db"
}

const NODE: Record<string, string> = { api: "gw", live: "state" }

/** The lanes an event travels, in order; empty when it stays in one place. */
export function hops(e: TraceEvent, lanes: Map<string, Lane>): Hop[] {
  const person = personId(e.person)
  if (e.from === "browsers") {
    const path = typeof e.detail.path === "string" ? e.detail.path : e.label.replace(/^(\d{3} )?[A-Z]+ /, "").split(/[ ?]/)[0]
    const out: Hop[] = []
    if (lanes.has(`${person}|gw`)) out.push({ lane: `${person}|gw`, out: true })
    const target = inside(path)
    if (target && lanes.has(`gw|${target}`)) out.push({ lane: `gw|${target}`, out: true })
    return out
  }
  if (e.from === "live" && e.to === "browser") {
    const out: Hop[] = [{ lane: "state|gw", out: true }]
    if (lanes.has(`${person}|gw`)) out.push({ lane: `${person}|gw`, out: false })
    return out
  }
  const to = NODE[e.to] ?? e.to
  let from = NODE[e.from] ?? e.from
  if (from === "gw" && to === "volumio") from = "search" // Volumio's REST API is asked for browsing and search
  if (from === to) return []
  if (lanes.has(`${from}|${to}`)) return [{ lane: `${from}|${to}`, out: true }]
  if (lanes.has(`${to}|${from}`)) return [{ lane: `${to}|${from}`, out: false }]
  return []
}

/** The node an event is about, for flashing when it has no lane. */
export const nodeOf = (name: string) => NODE[name] ?? name
