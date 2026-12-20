/**
 * The developer console's data: the server's trace events and figures
 * (/api/dev/events, /api/dev/stats), and the map of the system they are drawn
 * on. Parsing is lenient: a missing field reads as empty, never as an error.
 */

export type TraceKind = "search" | "playback" | "volumio" | "external" | "data" | "error"

export interface TraceEvent {
  id: number
  at: number
  kind: TraceKind
  from: string
  to: string
  label: string
  trace: string
  person: string
  ms: number | null
  /** Ties a request's or call's start to its end. */
  span: number
  /** "start" (live only, never kept), "end", or "" for a one-way message. */
  phase: "" | "start" | "end"
  detail: Record<string, unknown>
}

const isObj = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v)
const num = (v: unknown, fallback = 0) => (typeof v === "number" && Number.isFinite(v) ? v : fallback)
const str = (v: unknown) => (typeof v === "string" ? v : "")
const arr = (v: unknown): unknown[] => (Array.isArray(v) ? v : [])
const KINDS = new Set(["search", "playback", "volumio", "external", "data", "error"])

export function parseTrace(value: unknown): TraceEvent | null {
  if (!isObj(value)) return null
  const kind = str(value.kind)
  return {
    id: num(value.id), at: num(value.at), kind: (KINDS.has(kind) ? kind : "data") as TraceKind,
    from: str(value.from), to: str(value.to), label: str(value.label), trace: str(value.trace), person: str(value.person),
    ms: typeof value.ms === "number" ? value.ms : null, span: num(value.span),
    phase: value.phase === "start" || value.phase === "end" ? value.phase : "", detail: isObj(value.detail) ? value.detail : {},
  }
}

export interface DevSearch { at: number; who: string; term: string; sources: string[]; waitedMs: number; ms: number; results: number; outcome: string }
export interface Transition { at: number; from: string; to: string; reason: string }
export interface MatchingSource { source: string; total: number; matched: number; missed: number; on: boolean }
export interface Process { name: string; cpu: number; memory: number }

export interface DevStats {
  serverTime: number
  system: {
    available: boolean; cpu: number; cores: number[]; ioWait: number; load: number[]; coreCount: number
    tempC: number | null; throttled: boolean | null; memTotal: number; memUsed: number; memCache: number; swapUsed: number
    diskTotal: number; diskUsed: number; diskPath: string; netIn: number; netOut: number; netName: string
    uptime: number; serverStart: number; processes: Process[]
  }
  traffic: {
    inPerSec: number; inP50: number; inP95: number; outPerSec: number; volumioMs: number; errors: number
    errorsBy: Record<string, number>; inHistory: number[]; outHistory: number[]; volumioHistory: number[]; nodeMs: Record<string, number>
  }
  slots: { total: number; holders: string[] }
  searches: DevSearch[]
  transitions: Transition[]
  matching: MatchingSource[]
  /** The recording-profile worker: whether TIDAL is set up, tracks still to read, and any rate-limit pause. */
  profiles: { configured: boolean; due: number; coolingUntil: number | null }
  /** The audio-features worker, in the same terms. */
  features: { configured: boolean; due: number; coolingUntil: number | null }
  browsers: number
  /** Who each browser following the live stream belongs to ("" when unknown). */
  viewers: string[]
  /** The live stream's current fields, shortened (lists as counts). */
  live: Record<string, unknown>
  volumio: { connected: boolean; lastUpdate: number | null }
  engine: { mode: string; phase: string; title: string; artist: string; requester: string; service: string; error: string }
}

const nums = (v: unknown) => arr(v).map((x) => num(x))
const numMap = (v: unknown) => Object.fromEntries(Object.entries(isObj(v) ? v : {}).map(([k, x]) => [k, num(x)]))

/** A background worker's status: whether it's set up, tracks still to read, and any pause the provider asked for. */
function worker(value: unknown): DevStats["profiles"] {
  const w = isObj(value) ? value : {}
  return { configured: w.configured === true, due: num(w.due), coolingUntil: typeof w.coolingUntil === "number" ? w.coolingUntil : null }
}

export function parseDevStats(value: unknown): DevStats {
  if (!isObj(value)) throw new Error("Unexpected developer stats")
  const s = isObj(value.system) ? value.system : {}
  const t = isObj(value.traffic) ? value.traffic : {}
  const slots = isObj(value.slots) ? value.slots : {}
  const volumio = isObj(value.volumio) ? value.volumio : {}
  const engine = isObj(value.engine) ? value.engine : {}
  return {
    serverTime: num(value.serverTime),
    system: {
      available: s.available === true, cpu: num(s.cpu), cores: nums(s.cores), ioWait: num(s.ioWait), load: nums(s.load), coreCount: num(s.coreCount),
      tempC: typeof s.tempC === "number" ? s.tempC : null, throttled: typeof s.throttled === "boolean" ? s.throttled : null,
      memTotal: num(s.memTotal), memUsed: num(s.memUsed), memCache: num(s.memCache), swapUsed: num(s.swapUsed),
      diskTotal: num(s.diskTotal), diskUsed: num(s.diskUsed), diskPath: str(s.diskPath), netIn: num(s.netIn), netOut: num(s.netOut), netName: str(s.netName),
      uptime: num(s.uptime), serverStart: num(s.serverStart),
      processes: arr(s.processes).filter(isObj).map((p) => ({ name: str(p.name), cpu: num(p.cpu), memory: num(p.memory) })),
    },
    traffic: {
      inPerSec: num(t.inPerSec), inP50: num(t.inP50), inP95: num(t.inP95), outPerSec: num(t.outPerSec), volumioMs: num(t.volumioMs), errors: num(t.errors),
      errorsBy: numMap(t.errorsBy), inHistory: nums(t.inHistory), outHistory: nums(t.outHistory), volumioHistory: nums(t.volumioHistory), nodeMs: numMap(t.nodeMs),
    },
    slots: { total: num(slots.total, 6), holders: arr(slots.holders).map(str) },
    searches: arr(value.searches).filter(isObj).map((x) => ({
      at: num(x.at), who: str(x.who), term: str(x.term), sources: arr(x.sources).map(str), waitedMs: num(x.waitedMs), ms: num(x.ms), results: num(x.results), outcome: str(x.outcome),
    })),
    transitions: arr(value.transitions).filter(isObj).map((x) => ({ at: num(x.at), from: str(x.from), to: str(x.to), reason: str(x.reason) })),
    matching: arr(value.matching).filter(isObj).map((x) => ({ source: str(x.source), total: num(x.total), matched: num(x.matched), missed: num(x.missed), on: x.on === true })),
    profiles: worker(value.profiles),
    features: worker(value.features),
    browsers: num(value.browsers),
    viewers: arr(value.viewers).map(str),
    live: isObj(value.live) ? value.live : {},
    volumio: { connected: volumio.connected === true, lastUpdate: typeof volumio.lastUpdate === "number" ? volumio.lastUpdate : null },
    engine: {
      mode: str(engine.mode) || "off", phase: str(engine.phase), title: str(engine.title), artist: str(engine.artist),
      requester: str(engine.requester), service: str(engine.service), error: str(engine.error),
    },
  }
}

/** Colours per kind, matching the legend. */
export const KIND_COLOR: Record<TraceKind, string> = {
  search: "oklch(0.84 0.12 85)",
  playback: "oklch(0.8 0.13 155)",
  volumio: "oklch(0.78 0.09 235)",
  external: "oklch(0.76 0.1 300)",
  data: "oklch(0.72 0.01 260)",
  error: "oklch(0.7 0.17 25)",
}

export const KIND_NAME: Record<TraceKind, string> = {
  search: "Search", playback: "Playback", volumio: "Volumio", external: "Other services", data: "Database", error: "Errors",
}

const bytes = new Intl.NumberFormat(undefined, { maximumFractionDigits: 1 })
export function formatBytes(n: number): string {
  if (n >= 1 << 30) return `${bytes.format(n / (1 << 30))} GB`
  if (n >= 1 << 20) return `${bytes.format(n / (1 << 20))} MB`
  if (n >= 1 << 10) return `${bytes.format(n / (1 << 10))} KB`
  return `${Math.round(n)} B`
}

export function formatDuration(seconds: number): string {
  const s = Math.max(0, Math.round(seconds))
  const d = Math.floor(s / 86400), h = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60)
  if (d) return `${d}d ${h}h`
  if (h) return `${h}h ${m}m`
  if (m) return `${m}m ${s % 60}s`
  return `${s}s`
}

export const formatMs = (ms: number) => (ms >= 1000 ? `${(ms / 1000).toFixed(ms >= 10000 ? 0 : 1)}s` : `${Math.round(ms)}ms`)

const clock = new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit", second: "2-digit", hour12: false })
export const clockTime = (seconds: number) => clock.format(seconds * 1000)

export const STATE_NAMES: Record<string, string> = {
  off: "Off", waiting: "Waiting", starting: "Starting", playing: "Playing", paused: "Paused", autoplay: "Autoplay",
}

/** Each state's usual phase; any other phase is worth showing. */
const USUAL_PHASE: Record<string, string> = { off: "disabled", waiting: "waiting", starting: "starting", playing: "playing", paused: "paused", autoplay: "autoplay" }
export const unusualPhase = (state: string, phase: string) => (phase && phase !== USUAL_PHASE[state] ? phase.replaceAll("_", " ") : "")
