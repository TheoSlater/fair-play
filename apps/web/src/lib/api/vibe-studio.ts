/** Vibe Studio: vibes built from a configuration the Vibe Engine plays. */
import { request } from "./client"
import { isRecord, parseQueue, ResponseShapeError } from "./parse"

export type Progression = "steady" | "build" | "windDown" | "waves"
export const PROGRESSIONS: Progression[] = ["steady", "build", "windDown", "waves"]

/** Mirrors vibe.Config on the server (version 1). Unset fields mean "any". */
export interface VibeConfig {
  version: 1
  genres?: string[]
  moods?: string[]
  tempo?: { target: number; tolerance: number; halfTime?: boolean }
  /** 0 ignores key, 1 keeps every transition harmonically close. */
  harmonic: number
  /** Starting key, e.g. "8A" or "Am". */
  key?: string
  progression: { kind: Progression; minutes?: number }
  /** 0 plays only the library, 1 only discoveries. */
  discovery: number
  /** 0 lets artists return sooner, 1 spaces them widely. */
  variety: number
  /** Targets for measured sound, each 0–1; a missing one isn't asked for. */
  feel?: Partial<Record<Feel, number>>
  /** How it was described in the studio; the studio reads these into the settings above. */
  words?: string
}

export type Feel = "energy" | "mood" | "danceability" | "acoustic"
export const FEELS: Feel[] = ["energy", "mood", "danceability", "acoustic"]

export const DEFAULT_CONFIG: VibeConfig = { version: 1, harmonic: 0.5, progression: { kind: "steady" }, discovery: 0, variety: 0.6 }

export interface Counted { name: string; count: number }

export interface StudioOptions {
  tracks: number
  genres: Counted[]
  moods: Counted[]
  tempo: { coverage: number; histogram: number[]; from: number; step: number }
  keys: { coverage: number; counts: Record<string, number> }
  /** Share of tracks with measured sound, and how the library spreads over each measure in tenths. */
  feel: { coverage: number; histograms: Record<Feel, number[]> }
  discovery: { available: boolean; spotify?: boolean }
  curves: Record<Progression, [number, number][]>
  attribution: { tidal: boolean }
}

export interface SavedVibe { id: string; name: string; config: VibeConfig; updatedAt: number }

export interface Studio { options: StudioOptions; saved: SavedVibe[] }

export interface PreviewTrack {
  key: string
  title: string
  artist: string
  familiar: boolean
  /** Minutes into the session. */
  at: number
  art?: string
  service?: string
  tempo?: number
  targetTempo?: number
  musicalKey?: string
  camelot?: string
  energy?: number
  mood?: number
  targetEnergy?: number
}

export interface Preview {
  spotifyFailed?: boolean
  candidates: number
  eligible: number
  sample: PreviewTrack[]
  curve: [number, number][]
  profiled: number
}

const str = (value: unknown): string => (typeof value === "string" ? value : "")
const num = (value: unknown, fallback = 0): number => (typeof value === "number" && Number.isFinite(value) ? value : fallback)
const list = (value: unknown): unknown[] => (Array.isArray(value) ? value : [])
const clamp01 = (value: unknown, fallback: number) => Math.min(1, Math.max(0, num(value, fallback)))

const points = (value: unknown): [number, number][] =>
  list(value).filter((p): p is [number, number] => Array.isArray(p) && p.length === 2 && p.every((n) => typeof n === "number"))

const counted = (value: unknown): Counted[] =>
  list(value).filter(isRecord).map((c) => ({ name: str(c.name), count: num(c.count) })).filter((c) => c.name)

const isProgression = (value: unknown): value is Progression => PROGRESSIONS.includes(value as Progression)

/** Reads a configuration leniently: anything unreadable falls back to the default. */
export function parseConfig(value: unknown): VibeConfig {
  const c = isRecord(value) ? value : {}
  const tempo = isRecord(c.tempo) && num(c.tempo.target) > 0
    ? { target: num(c.tempo.target), tolerance: num(c.tempo.tolerance, 8), ...(c.tempo.halfTime === true ? { halfTime: true } : {}) }
    : undefined
  const progression = isRecord(c.progression) && isProgression(c.progression.kind)
    ? { kind: c.progression.kind, ...(num(c.progression.minutes) > 0 ? { minutes: num(c.progression.minutes) } : {}) }
    : { kind: "steady" as const }
  const strings = (v: unknown) => list(v).filter((s): s is string => typeof s === "string" && s !== "")
  const genres = strings(c.genres)
  const moods = strings(c.moods)
  const feelIn = isRecord(c.feel) ? c.feel : {}
  const feel: Partial<Record<Feel, number>> = {}
  for (const name of FEELS) {
    const v = feelIn[name]
    if (typeof v === "number" && Number.isFinite(v)) feel[name] = Math.min(1, Math.max(0, v))
  }
  return {
    version: 1,
    ...(genres.length ? { genres } : {}),
    ...(moods.length ? { moods } : {}),
    ...(tempo ? { tempo } : {}),
    harmonic: clamp01(c.harmonic, DEFAULT_CONFIG.harmonic),
    ...(str(c.key) ? { key: str(c.key) } : {}),
    progression,
    discovery: clamp01(c.discovery, 0),
    variety: clamp01(c.variety, DEFAULT_CONFIG.variety),
    ...(Object.keys(feel).length ? { feel } : {}),
    ...(str(c.words).trim() ? { words: str(c.words).trim() } : {}),
  }
}

function parseSaved(value: unknown): SavedVibe[] {
  return list(value).filter(isRecord).map((v) => ({ id: str(v.id), name: str(v.name), config: parseConfig(v.config), updatedAt: num(v.updatedAt) }))
    .filter((v) => v.id && v.name)
}

export function parseStudio(value: unknown): Studio {
  if (!isRecord(value) || !isRecord(value.options)) throw new ResponseShapeError("vibe studio")
  const o = value.options
  const tempo = isRecord(o.tempo) ? o.tempo : {}
  const keys = isRecord(o.keys) ? o.keys : {}
  const curves = isRecord(o.curves) ? o.curves : {}
  const feel = isRecord(o.feel) ? o.feel : {}
  const histograms = isRecord(feel.histograms) ? feel.histograms : {}
  const counts: Record<string, number> = {}
  if (isRecord(keys.counts)) for (const [code, n] of Object.entries(keys.counts)) if (typeof n === "number") counts[code] = n
  return {
    options: {
      tracks: num(o.tracks),
      genres: counted(o.genres),
      moods: counted(o.moods),
      tempo: { coverage: num(tempo.coverage), histogram: list(tempo.histogram).map((n) => num(n)), from: num(tempo.from, 60), step: num(tempo.step, 5) },
      keys: { coverage: num(keys.coverage), counts },
      feel: {
        coverage: num(feel.coverage),
        histograms: Object.fromEntries(FEELS.map((name) => [name, list(histograms[name]).map((n) => num(n))])) as Record<Feel, number[]>,
      },
      discovery: { available: isRecord(o.discovery) && o.discovery.available === true, spotify: isRecord(o.discovery) && o.discovery.spotify === true },
      curves: Object.fromEntries(PROGRESSIONS.map((kind) => [kind, points(curves[kind])])) as Record<Progression, [number, number][]>,
      attribution: { tidal: isRecord(o.attribution) && o.attribution.tidal === true },
    },
    saved: parseSaved(value.saved),
  }
}

export function parsePreview(value: unknown): Preview {
  if (!isRecord(value)) throw new ResponseShapeError("vibe preview")
  const opt = (v: unknown) => (typeof v === "number" && v > 0 ? v : undefined)
  return {
    candidates: num(value.candidates),
    eligible: num(value.eligible),
    spotifyFailed: value.spotifyFailed === true,
    profiled: num(value.profiled),
    curve: points(value.curve),
    sample: list(value.sample).filter(isRecord).map((t) => {
      const track: PreviewTrack = { key: str(t.key), title: str(t.title), artist: str(t.artist), familiar: t.familiar === true, at: num(t.at) }
      if (str(t.art)) track.art = str(t.art)
      if (str(t.service)) track.service = str(t.service)
      if (opt(t.tempo)) track.tempo = opt(t.tempo)
      if (opt(t.targetTempo)) track.targetTempo = opt(t.targetTempo)
      if (str(t.musicalKey)) track.musicalKey = str(t.musicalKey)
      if (str(t.camelot)) track.camelot = str(t.camelot)
      if (typeof t.energy === "number") track.energy = t.energy
      if (typeof t.mood === "number") track.mood = t.mood
      if (opt(t.targetEnergy)) track.targetEnergy = opt(t.targetEnergy)
      return track
    }).filter((t) => t.key),
  }
}

export const studioApi = {
  studio: (signal?: AbortSignal) => request("/api/vibe-studio", parseStudio, { signal }),
  preview: (config: VibeConfig, signal?: AbortSignal) => request("/api/vibe-studio/preview", parsePreview, { body: { config }, signal }),
  play: (config: VibeConfig, name: string) => request("/api/vibe-studio/play", parseQueue, { body: { config, name } }),
  save: (config: VibeConfig, name: string, id?: string) =>
    request("/api/vibe-studio/save", (v) => ({ id: isRecord(v) ? str(v.id) : "", saved: parseSaved(isRecord(v) ? v.saved : []) }),
      { body: { config, name, ...(id ? { id } : {}) } }),
  remove: (id: string) => request("/api/vibe-studio/delete", (v) => parseSaved(isRecord(v) ? v.saved : []), { body: { id } }),
}
