/** Geometry and wording for Vibe Studio, kept apart so it can be tested. */
import type { Feel, Preview, Progression, VibeConfig } from "@/lib/api/vibe-studio"

const NOTES = ["C", "D♭", "D", "E♭", "E", "F", "F♯", "G", "A♭", "A", "B♭", "B"]

/** One number on the Camelot wheel: a major key (B) and its relative minor (A). */
export interface WheelSlot { number: number; major: string; minor: string }

/** The wheel from 1 to 12; neighbours are a fifth apart. */
export const WHEEL: WheelSlot[] = Array.from({ length: 12 }, (_, pc) => ({
  number: ((7 * pc) % 12 + 7) % 12 + 1,
  major: NOTES[pc],
  minor: NOTES[(pc + 9) % 12] + "m",
})).sort((a, b) => a.number - b.number)

/** Camelot codes one step from code: either side on the wheel and its relative. */
export function camelotNeighbours(code: string): string[] {
  const match = /^(\d{1,2})([AB])$/.exec(code)
  if (!match) return []
  const n = Number(match[1])
  const letter = match[2]
  const step = (d: number) => ((n - 1 + d + 12) % 12) + 1
  return [`${step(-1)}${letter}`, `${step(1)}${letter}`, `${n}${letter === "A" ? "B" : "A"}`]
}

const polar = (cx: number, cy: number, r: number, turn: number) => {
  const a = turn * 2 * Math.PI - Math.PI / 2
  return [cx + r * Math.cos(a), cy + r * Math.sin(a)] as const
}
const f = (n: number) => Number(n.toFixed(2))

/** An annular sector from turn a0 to a1 (0 is twelve o'clock). */
export function sector(cx: number, cy: number, inner: number, outer: number, a0: number, a1: number): string {
  const [x0, y0] = polar(cx, cy, outer, a0)
  const [x1, y1] = polar(cx, cy, outer, a1)
  const [x2, y2] = polar(cx, cy, inner, a1)
  const [x3, y3] = polar(cx, cy, inner, a0)
  const large = a1 - a0 > 0.5 ? 1 : 0
  return `M${f(x0)} ${f(y0)}A${outer} ${outer} 0 ${large} 1 ${f(x1)} ${f(y1)}L${f(x2)} ${f(y2)}A${inner} ${inner} 0 ${large} 0 ${f(x3)} ${f(y3)}Z`
}

export const labelAt = (cx: number, cy: number, r: number, turn: number) => polar(cx, cy, r, turn).map(f) as [number, number]

/** A progression curve (x 0..1, level -1..1) as a path in a w×h box. */
export function curvePath(points: [number, number][], w: number, h: number, pad = 3): string {
  if (!points.length) return ""
  const y = (level: number) => pad + ((1 - level) / 2) * (h - 2 * pad)
  return points.map(([x, level], i) => `${i ? "L" : "M"}${f(pad + x * (w - 2 * pad))} ${f(y(level))}`).join("")
}

/** A line through values (gaps where a value is unknown) between lo and hi. */
export function linePath(values: (number | undefined)[], w: number, h: number, lo: number, hi: number, pad = 6): string {
  if (values.length < 1 || hi <= lo) return ""
  const x = (i: number) => pad + (values.length === 1 ? 0.5 : i / (values.length - 1)) * (w - 2 * pad)
  const y = (v: number) => pad + (1 - (v - lo) / (hi - lo)) * (h - 2 * pad)
  let out = ""
  let pen = false
  values.forEach((v, i) => {
    if (v === undefined) { pen = false; return }
    out += `${pen ? "L" : "M"}${f(x(i))} ${f(y(v))}`
    pen = true
  })
  return out
}

/** The tempo span a preview chart shows: its tempos and targets, padded. */
export function tempoSpan(preview: Preview | undefined): [number, number] {
  const values = (preview?.sample ?? []).flatMap((t) => [t.tempo, t.targetTempo]).filter((v): v is number => v !== undefined)
  if (!values.length) return [90, 130]
  const lo = Math.min(...values)
  const hi = Math.max(...values)
  const pad = Math.max(4, (hi - lo) * 0.15)
  return [Math.floor(lo - pad), Math.ceil(hi + pad)]
}

export const PROGRESSION_LABELS: Record<Progression, string> = { steady: "Steady", build: "Build", windDown: "Wind down", waves: "Waves" }

export const DISCOVERY_STEPS: { value: number; label: string }[] = [
  { value: 0, label: "Library" },
  { value: 0.25, label: "Mostly library" },
  { value: 0.5, label: "Mixed" },
  { value: 0.75, label: "Mostly new" },
  { value: 1, label: "New only" },
]

export function harmonicLabel(value: number): string {
  if (value < 0.15) return "Off"
  if (value < 0.45) return "Loose"
  if (value < 0.75) return "Smooth"
  return "Strict"
}

export function varietyLabel(value: number): string {
  if (value < 0.3) return "Close"
  if (value < 0.7) return "Balanced"
  return "Wide"
}

export const FEEL_NAMES: Record<Feel, string> = { energy: "Energy", mood: "Positivity", danceability: "Danceability", acoustic: "Acoustic" }

const FEEL_WORDS: Record<Feel, string[]> = {
  energy: ["Calm", "Gentle", "Steady", "Lively", "Intense"],
  mood: ["Sombre", "Wistful", "Even", "Bright", "Upbeat"],
  danceability: ["Still", "Loose", "Swaying", "Groovy", "Danceable"],
  acoustic: ["Electric", "Mostly electric", "Mixed", "Mostly acoustic", "Acoustic"],
}

/** A word for a feel target: "Intense" for energy 0.9. */
export function feelLabel(name: Feel, value: number): string {
  return FEEL_WORDS[name][Math.min(4, Math.max(0, Math.floor(value * 5)))]
}

/** Sets or clears one feel target, dropping the object when it empties. */
export function setFeel(feel: VibeConfig["feel"], name: Feel, value: number | undefined): VibeConfig["feel"] {
  const next = { ...feel }
  if (value === undefined) delete next[name]
  else next[name] = Math.round(value * 100) / 100
  return Object.keys(next).length ? next : undefined
}

/** The name a vibe gets when nobody names it. */
export function suggestName(config: VibeConfig): string {
  const parts: string[] = []
  if (config.moods?.length) parts.push(capital(config.moods[0]))
  else if (config.feel?.energy !== undefined) parts.push(feelLabel("energy", config.feel.energy))
  if (config.genres?.length) parts.push(config.genres.slice(0, 2).join(" & "))
  if (!parts.length && config.tempo) parts.push(`${Math.round(config.tempo.target)} BPM`)
  if (config.progression.kind !== "steady") parts.push(PROGRESSION_LABELS[config.progression.kind].toLowerCase())
  return parts.join(" ").trim() || "Custom vibe"
}

const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

/** A stable text for a configuration, for cache keys and comparisons. */
export function configKey(config: VibeConfig): string {
  const sorted = (list?: string[]) => (list?.length ? [...list].sort() : undefined)
  // Keys sorted at every level, so the same settings built in a different order compare equal.
  const stable = (value: unknown): unknown => {
    if (Array.isArray(value)) return value.map(stable)
    if (value && typeof value === "object") {
      return Object.fromEntries(Object.entries(value).filter(([, v]) => v !== undefined).sort(([a], [b]) => a.localeCompare(b)).map(([k, v]) => [k, stable(v)]))
    }
    return value
  }
  return JSON.stringify(stable({ ...config, genres: sorted(config.genres), moods: sorted(config.moods) }))
}

export function toggle(list: string[] | undefined, value: string): string[] | undefined {
  const next = list?.includes(value) ? list.filter((v) => v !== value) : [...(list ?? []), value]
  return next.length ? next : undefined
}
