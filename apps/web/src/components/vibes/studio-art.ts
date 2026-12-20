/**
 * The studio's LED panel: the vibe being built, drawn with the picker's
 * round dots and palettes, shaded through many brightness steps. It is the
 * session as a skyline of bars, read left to right:
 *
 * - The skyline's shape is the shape over time (build rises, wind down
 *   falls, waves roll, steady holds) and its height is the energy.
 * - It kicks on every beat at the tempo the vibe will play; groove makes
 *   alternate bars bounce on a swung off-beat, floaty music sways instead.
 * - Electronic music draws chunky bars with crisp caps and a peak dot held
 *   above; acoustic music draws thin bars that fade softly into their tops.
 * - Positivity picks the palette (cool to warm) unless a genre is chosen,
 *   when it wears that genre's card colours.
 * - Variety roughens the skyline and key mixing smooths bar into bar;
 *   discovery sparkles new dots above it,
 *   and a playhead walks it a bar of music at a time.
 */
import type { StudioOptions, VibeConfig } from "@/lib/api/vibe-studio"
import { PALETTES, hash, lookFor, noise, rand, type Look, type Palette } from "./led"

export interface ArtParams {
  energy: number
  mood: number
  dance: number
  acoustic: number
  bpm: number
  variety: number
  harmonic: number
  discovery: number
  /** The progression curve as levels -1..1 at even steps across the session. */
  shape: number[]
}

export interface StudioArt {
  palette: Palette
  params: ArtParams
  seed: number
}

const SHAPE_STEPS = 48

/** Positivity to palette, coolest first; acoustic music leans earthier. */
const MOOD_PALETTES: Palette[] = [PALETTES.sky, PALETTES.violet, PALETTES.ice, PALETTES.chalk, PALETTES.peach, PALETTES.amber, PALETTES.gold]
const EARTHY: Palette[] = [PALETTES.sky, PALETTES.teal, PALETTES.moss, PALETTES.chalk, PALETTES.peach, PALETTES.coral, PALETTES.amber]

/** Resamples a progression curve to even steps. */
export function sampleShape(points: [number, number][] | undefined): number[] {
  if (!points?.length) return Array<number>(SHAPE_STEPS).fill(0)
  return Array.from({ length: SHAPE_STEPS }, (_, i) => {
    const x = i / (SHAPE_STEPS - 1)
    const j = points.findIndex(([px]) => px >= x)
    if (j <= 0) return points[j < 0 ? points.length - 1 : 0][1]
    const [x0, y0] = points[j - 1]
    const [x1, y1] = points[j]
    return y0 + ((y1 - y0) * (x - x0)) / Math.max(1e-6, x1 - x0)
  })
}

/** What the panel shows for a config. */
export function studioArt(config: VibeConfig, options: Pick<StudioOptions, "curves"> | undefined): StudioArt {
  const energy = config.feel?.energy ?? 0.5
  const mood = config.feel?.mood ?? 0.5
  const acoustic = config.feel?.acoustic ?? 0.45
  const genre = config.genres?.[0]
  const genreLook: Look | undefined = genre ? lookFor(genre) : undefined
  const table = acoustic >= 0.65 ? EARTHY : MOOD_PALETTES
  const moodPalette = table[Math.min(table.length - 1, Math.floor(mood * table.length))]
  const bpm = config.tempo?.target ?? genreLook?.bpm ?? Math.round(78 + energy * 64)
  return {
    palette: genreLook?.palette ?? moodPalette,
    seed: hash(genre ?? "studio"),
    params: {
      energy,
      mood,
      dance: config.feel?.danceability ?? 0.5,
      acoustic,
      bpm,
      variety: config.variety,
      harmonic: config.harmonic,
      discovery: config.discovery,
      shape: sampleShape(options?.curves[config.progression.kind]),
    },
  }
}

const mix = (a: number, b: number, k: number) => a + (b - a) * k

/** Moves params toward a target by k (0..1), so a change morphs rather than jumps. */
export function easeParams(from: ArtParams, to: ArtParams, k: number): ArtParams {
  return {
    energy: mix(from.energy, to.energy, k),
    mood: mix(from.mood, to.mood, k),
    dance: mix(from.dance, to.dance, k),
    acoustic: mix(from.acoustic, to.acoustic, k),
    bpm: mix(from.bpm, to.bpm, k),
    variety: mix(from.variety, to.variety, k),
    harmonic: mix(from.harmonic, to.harmonic, k),
    discovery: mix(from.discovery, to.discovery, k),
    shape: to.shape.map((v, i) => mix(from.shape[i] ?? v, v, k)),
  }
}

function rgb(hex: string): [number, number, number] {
  const v = Number.parseInt(hex.slice(1), 16)
  return [(v >> 16) & 255, (v >> 8) & 255, v & 255]
}
const hex = (c: number[]) => `#${c.map((v) => Math.round(v).toString(16).padStart(2, "0")).join("")}`

/** A palette part way to another, for crossfading colours. */
export function mixPalette(a: Palette, b: Palette, k: number): Palette {
  const m = (x: string, y: string) => hex(rgb(x).map((v, i) => mix(v, rgb(y)[i], k)))
  return { ground: m(a.ground, b.ground), ink: m(a.ink, b.ink), dim: m(a.dim, b.dim) }
}

export interface ArtFrame {
  cols: number
  /** Beats since the panel started. */
  beat: number
  pointer: { x: number; y: number } | null
  /** Leave the panel's ground clear, so the dots sit on whatever is behind. */
  clear?: boolean
}

/** Brightness steps a dot can sit at; dots are batched into one path per step. */
const STEPS = 14

/**
 * The colour of each brightness step: from barely there through the
 * palette's dim to its ink, the brightest lifted toward white, so the
 * panel shades like a lit surface rather than switching between two tones.
 */
export function ramp(palette: Palette): { colour: string; alpha: number }[] {
  const g = rgb(palette.ground)
  const d = rgb(palette.dim)
  const k = rgb(palette.ink)
  const low = d.map((v, i) => mix(g[i], v, 0.55))
  return Array.from({ length: STEPS }, (_, i) => {
    const t = i / (STEPS - 1)
    let c: number[]
    if (t < 0.4) c = low.map((v, j) => mix(v, d[j], t / 0.4))
    else if (t < 0.85) c = d.map((v, j) => mix(v, k[j], (t - 0.4) / 0.45))
    else c = k.map((v) => mix(v, 255, ((t - 0.85) / 0.15) * 0.35))
    return { colour: hex(c), alpha: 0.16 + 0.84 * Math.pow(t, 0.7) }
  })
}

const smooth = (e0: number, e1: number, x: number) => {
  const t = Math.min(1, Math.max(0, (x - e0) / (e1 - e0)))
  return t * t * (3 - 2 * t)
}

/** How hard the beat lands at this point in it: a kick that decays, accented on the bar. */
function kickAt(p: ArtParams, beat: number): number {
  const phase = beat - Math.floor(beat)
  const bar = Math.floor(beat) % 4 === 0 ? 1.3 : 1
  // Soft music swells; electronic music hits.
  return Math.exp(-phase * mix(10, 3.5, p.acoustic)) * bar * (0.03 + p.dance * 0.13) * (0.6 + p.energy * 0.4)
}

/**
 * A bar's height at a column, 0..1 of the panel: the session's energy at
 * that point in its shape, kicked by the beat, bounced by the groove and
 * roughened by variety. Without the beat, for the peak dots: pass kick 0.
 */
export function barHeight(p: ArtParams, seed: number, col: number, cols: number, beat: number, withBeat = true): number {
  const x = (col + 0.5) / cols
  const shape = p.shape[Math.min(p.shape.length - 1, Math.floor(x * p.shape.length))] ?? 0
  // Energy sets where the skyline sits; the shape always has room to show around it.
  let h = 0.2 + p.energy * 0.42 + shape * 0.2
  // Variety: neighbours differ more, reshuffled every beat when electronic, drifting when acoustic.
  const when = p.acoustic < 0.5 ? Math.floor(beat) * 0.7 : beat * 0.35
  // Key mixing: the closer tracks are kept harmonically, the smoother bar flows into bar.
  h += (noise(seed, col * mix(1.1, 0.3, p.harmonic), when) - 0.5) * (0.04 + p.variety * 0.3)
  if (!withBeat) return Math.min(0.96, Math.max(0.04, h))
  h += kickAt(p, beat)
  const phase = beat - Math.floor(beat)
  if (p.dance > 0.4) {
    // Groove: a swung off-beat lifts every other bar, so the skyline bounces.
    const swing = 0.5 + (p.dance - 0.4) * 0.25
    const off = Math.exp(-Math.abs(phase - swing) * 12) * (p.dance - 0.4) * 0.22
    h += col % 2 ? off : -off * 0.3
  } else {
    // Floaty: no beat to bounce on, so it sways.
    h += Math.sin(x * 5 - beat * 0.4) * (0.4 - p.dance) * 0.12
  }
  return Math.min(0.96, Math.max(0.03, h))
}

/**
 * How lit one dot is, 0..1. Each bar is lit from its top down, like light
 * falling on a ridge, with a band of light rolling along the skyline in
 * time. Electronic bars end in a crisp lit cap with a peak dot above;
 * acoustic bars fade softly into their tops.
 */
export function intensity(p: ArtParams, y: number, h: number, peak: number, roll: number, kick: number): number {
  if (y > h + 0.5) {
    // The peak dot: where the bar would reach without the beat, held above it.
    if (p.acoustic < 0.5 && Math.abs(y - peak) < 0.5 && peak > h + 0.5) return 0.5 + (0.5 - p.acoustic) * 0.6
    return 0.03 * (1 - smooth(h, h + 3, y))
  }
  const t = y / Math.max(0.5, h)
  let lit = 0.08 + Math.pow(t, 1.2) * (0.62 + p.energy * 0.18) + roll * roll * 0.3 + kick * 1.6
  // The top: a crisp cap when electronic, a soft fade when acoustic.
  const edge = h + 0.5 - y
  if (edge < 1) lit *= mix(edge, 1, 1 - p.acoustic)
  else if (edge < 1.6 && p.acoustic < 0.5) lit = Math.max(lit, 0.85)
  return Math.min(1, Math.max(0, Math.pow(lit, 1.25)))
}

/** Paints one frame. `width` and `height` are in device pixels. */
export function drawStudio(ctx: CanvasRenderingContext2D, width: number, height: number, art: { palette: Palette; params: ArtParams; seed: number }, frame: ArtFrame) {
  const { cols, beat, pointer, clear } = frame
  const { palette, params: p, seed } = art
  const cell = width / cols
  const rows = Math.max(3, Math.round(height / cell))
  const radius = cell * 0.36
  if (clear) ctx.clearRect(0, 0, width, height)
  else {
    ctx.fillStyle = palette.ground
    ctx.fillRect(0, 0, width, height)
  }

  const paths = Array.from({ length: STEPS }, () => new Path2D())
  const squash = height / (rows * cell)
  // The playhead walks the session a column per bar of music.
  const head = Math.floor(beat / 4) % cols
  const kick = kickAt(p, beat)
  // Discovery: new dots light up above the skyline on the beat and fade across it.
  const tick = Math.floor(beat)
  const sparkle = new Map<number, number>()
  for (let i = 0; i < Math.round(p.discovery * cols * 0.4); i++) {
    sparkle.set(Math.floor(rand(seed + tick, i) * cols * rows), 0.6 + rand(seed + tick, i + 999) * 0.4)
  }
  // Electronic music draws chunky bars two dots wide.
  const barWidth = p.acoustic < 0.3 ? 2 : 1
  for (let col = 0; col < cols; col++) {
    const bar = col - (col % barWidth)
    const h = barHeight(p, seed, bar, cols, beat) * rows
    const peak = barHeight(p, seed, bar, cols, beat, false) * rows + 1.4
    const x = (col + 0.5) / cols
    const roll = 0.5 + 0.5 * Math.sin(x * mix(9, 5, p.acoustic) - beat * Math.PI * 0.5)
    for (let row = 0; row < rows; row++) {
      // Measured up from the floor.
      const y = rows - row - 0.5
      let lit = intensity(p, y, h, peak, roll, kick)
      if (col === head && y <= h + 0.5) lit = Math.min(1, lit + 0.15 + lit * 0.3)
      const spark = sparkle.get(row * cols + col)
      if (spark !== undefined && y > h + 1) lit = Math.max(lit, spark * (1 - (beat - tick) * 0.7))
      if (pointer) {
        // Dots near the pointer wake up, like a finger on a light table.
        const dist = Math.hypot(col + 0.5 - pointer.x * cols, row + 0.5 - pointer.y * rows)
        if (dist < 3.2) lit = Math.min(1, lit + (1 - dist / 3.2) * 0.6)
      }
      const step = Math.round(lit * (STEPS - 1))
      const cx = (col + 0.5) * cell
      const cy = (row + 0.5) * cell * squash
      paths[step].moveTo(cx + radius, cy)
      paths[step].arc(cx, cy, radius, 0, Math.PI * 2)
    }
  }
  const colours = ramp(palette)
  for (let i = 0; i < STEPS; i++) {
    ctx.globalAlpha = colours[i].alpha
    ctx.fillStyle = colours[i].colour
    ctx.fill(paths[i])
  }
  ctx.globalAlpha = 1
}
