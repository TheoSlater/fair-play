/**
 * LED matrix fields for vibe cards. Each genre gets a pattern (a function of
 * grid position and time) and a palette; the renderer lights round dots at
 * three levels like a real LED panel: off (faint), dim and lit. Time is
 * counted in beats at the genre's tempo. Everything
 * draws on a 2D canvas, batched into one path per level.
 */

export type Pattern = "crystal" | "silk" | "grain" | "pulse" | "streak" | "swirl" | "mosaic" | "rain" | "bars" | "scan" | "ripple" | "orbit" | "checker" | "wave"

export interface Palette {
  /** Panel background. */
  ground: string
  /** Lit dots. */
  ink: string
  /** Half-lit dots. */
  dim: string
}

export interface Look {
  pattern: Pattern
  palette: Palette
  seed: number
  /** The genre's typical tempo. Patterns run on beats, so the card moves in time. */
  bpm: number
  /** Beats per step of the pattern, over the usual; ambient barely has a pulse, so it drifts. */
  stretch?: number
}

export const PALETTES = {
  ice: { ground: "#071019", ink: "#9FBEDC", dim: "#31486B" },
  rose: { ground: "#180707", ink: "#DC9E9E", dim: "#32506C" },
  moss: { ground: "#0B1807", ink: "#BADC9E", dim: "#366C32" },
  amber: { ground: "#170D04", ink: "#F2C46B", dim: "#6E4A1C" },
  violet: { ground: "#100819", ink: "#CDA9F5", dim: "#4B2E73" },
  teal: { ground: "#04130F", ink: "#8EE0C8", dim: "#1F5A4C" },
  coral: { ground: "#1A0906", ink: "#FF9E7A", dim: "#6B2E22" },
  chalk: { ground: "#0E0E10", ink: "#ECE6DA", dim: "#4A4740" },
  gold: { ground: "#141004", ink: "#F5DC7A", dim: "#5E5016" },
  cyan: { ground: "#03121A", ink: "#7FE6F2", dim: "#175463" },
  lime: { ground: "#0C1404", ink: "#D4F27A", dim: "#4A5E16" },
  magenta: { ground: "#170616", ink: "#F29EE0", dim: "#62245A" },
  sky: { ground: "#060C1A", ink: "#A6C4FF", dim: "#2A3F73" },
  peach: { ground: "#180D08", ink: "#FFC6A0", dim: "#6B4430" },
} satisfies Record<string, Palette>

/** Hand-tuned looks for the genres the office plays most; others are derived from the name. */
const PRESETS: Record<string, Omit<Look, "seed">> = {
  // The mix (the whole library, "Office Mix"): see lookKey.
  mix: { pattern: "mosaic", palette: PALETTES.chalk, bpm: 120 },
  house: { pattern: "pulse", palette: PALETTES.amber, bpm: 124 },
  "deep house": { pattern: "crystal", palette: PALETTES.ice, bpm: 122 },
  "jazz house": { pattern: "silk", palette: PALETTES.teal, bpm: 120 },
  jazz: { pattern: "silk", palette: PALETTES.rose, bpm: 110 },
  soul: { pattern: "crystal", palette: PALETTES.coral, bpm: 96 },
  "psychedelic rock": { pattern: "swirl", palette: PALETTES.violet, bpm: 112 },
  "drum & bass": { pattern: "streak", palette: PALETTES.moss, bpm: 174 },
  electronic: { pattern: "grain", palette: PALETTES.ice, bpm: 128 },
  ambient: { pattern: "crystal", palette: PALETTES.teal, bpm: 70, stretch: 4 },
}

export function hash(text: string): number {
  let h = 2166136261
  for (let i = 0; i < text.length; i++) h = Math.imul(h ^ text.charCodeAt(i), 16777619)
  return h >>> 0
}

const PATTERNS: Pattern[] = ["crystal", "silk", "grain", "swirl", "pulse", "rain", "bars", "scan", "ripple", "orbit", "checker", "wave", "mosaic", "streak"]

/** The key a vibe's look is found by: the mix has its own, whatever the room is called. */
export const lookKey = (vibe: { name: string; mix?: boolean }) => (vibe.mix ? "mix" : vibe.name)

export function lookFor(genre: string): Look {
  const key = genre.toLocaleLowerCase()
  const seed = hash(key)
  const preset = PRESETS[key]
  if (preset) return { ...preset, seed }
  const palettes = Object.values(PALETTES)
  return { pattern: PATTERNS[seed % PATTERNS.length], palette: palettes[(seed >>> 8) % palettes.length], bpm: 120, seed }
}

/**
 * Looks for a set of genres shown together: presets first, then each derived
 * look steps past patterns and palettes already on screen so neighbours differ.
 */
export function looksFor(genres: string[]): Look[] {
  const palettes = Object.values(PALETTES)
  const looks = genres.map(lookFor)
  const pattern = new Map<Pattern, number>()
  const palette = new Map<Palette, number>()
  const used = (look: Look) => (pattern.get(look.pattern) ?? 0) * 2 + (palette.get(look.palette) ?? 0) * 3
  const take = (look: Look) => {
    pattern.set(look.pattern, (pattern.get(look.pattern) ?? 0) + 1)
    palette.set(look.palette, (palette.get(look.palette) ?? 0) + 1)
  }
  genres.forEach((genre, i) => { if (PRESETS[genre.toLocaleLowerCase()]) take(looks[i]) })
  return looks.map((look, i) => {
    if (PRESETS[genres[i].toLocaleLowerCase()]) return look
    let best = look
    for (let p = 0; p < PATTERNS.length; p++) {
      for (let c = 0; c < palettes.length; c++) {
        const next = { ...look, pattern: PATTERNS[(look.seed + p) % PATTERNS.length], palette: palettes[((look.seed >>> 8) + c) % palettes.length] }
        if (used(next) < used(best)) best = next
      }
    }
    take(best)
    return best
  })
}

/** Deterministic 0..1 from a seed and index. */
export const rand = (seed: number, i: number) => (hash(`${seed}:${i}`) % 10000) / 10000

/** Smooth value noise on a lattice, 0..1. */
export function noise(seed: number, x: number, y: number): number {
  const xi = Math.floor(x)
  const yi = Math.floor(y)
  const fx = x - xi
  const fy = y - yi
  const corner = (cx: number, cy: number) => rand(seed, cx * 7919 + cy * 104729)
  const sx = fx * fx * (3 - 2 * fx)
  const sy = fy * fy * (3 - 2 * fy)
  const top = corner(xi, yi) + (corner(xi + 1, yi) - corner(xi, yi)) * sx
  const bottom = corner(xi, yi + 1) + (corner(xi + 1, yi + 1) - corner(xi, yi + 1)) * sx
  return top + (bottom - top) * sy
}

/** Lit level of one dot: 0 off, 1 dim, 2 lit. */
function level(look: Look, col: number, row: number, cols: number, rows: number, t: number): number {
  const { seed } = look
  const u = col / cols
  const v = row / rows
  const aspect = rows / cols
  switch (look.pattern) {
    case "crystal": {
      // Ripples from a handful of centres, drawn as contour lines.
      let sum = 0
      for (let i = 0; i < 5; i++) {
        const cx = rand(seed, i)
        const cy = rand(seed, i + 9) * aspect
        const d = Math.hypot(u - cx, v * aspect - cy * aspect)
        sum += Math.sin(d * 26 - t * ((Math.PI * 2) / 16) + i)
      }
      const f = (sum / 5 + 1) / 2
      const band = (f * 3) % 1
      return band < 0.16 ? 2 : f > 0.78 ? 1 : 0
    }
    case "silk": {
      // A ribbon of warped sine folds.
      let x = u * 3.2
      let y = v * 3.2 * aspect
      x += 1.5 * Math.sin(y * 1.3 + t * ((Math.PI * 2) / 32) + seed % 7)
      y += 1.5 * Math.cos(x * 1.1 - t * ((Math.PI * 2) / 38))
      const f = (Math.sin(x * 2 + Math.sin(y * 3)) + 1) / 2
      const band = (f * 3) % 1
      return band < 0.18 ? 2 : band < 0.3 ? 1 : 0
    }
    case "grain": {
      const f = noise(seed, col / 4 + t * 0.2, row / 4 - t * 0.1)
      const sparkle = rand(seed, col * 131 + row * 977 + Math.floor(t * 2)) > 0.97
      return sparkle || f > 0.72 ? 2 : f > 0.55 ? 1 : 0
    }
    case "pulse": {
      // A four-to-the-floor kick: rings leave the centre on each beat.
      const beat = t
      const kick = Math.exp(-(beat % 1) * 4)
      const d = Math.hypot(u - 0.5, (v - 0.5) * aspect)
      const ring = Math.sin(d * 34 - beat * Math.PI * 2)
      if (ring > 0.82) return 2
      return ring > 0.4 - kick * 0.5 ? 1 : 0
    }
    case "streak": {
      // Fast diagonal breaks with a little row jitter.
      const jitter = rand(seed, row + Math.floor(t * 2) * 97) * 0.12
      const f = (u * 1.4 + v * 0.8 + jitter - t * 0.5) * 4
      const phase = f - Math.floor(f)
      return phase < 0.12 ? 2 : phase < 0.3 ? 1 : 0
    }
    case "swirl": {
      const x = u - 0.5
      const y = (v - 0.5) * aspect
      const r = Math.hypot(x, y)
      const a = Math.atan2(y, x)
      const f = (Math.sin(a * 3 + r * 18 - t * ((Math.PI * 2) / 8)) + 1) / 2
      return f > 0.86 ? 2 : f > 0.62 ? 1 : 0
    }
    case "mosaic": {
      // Blocks that flip between levels, like tiles from every other card.
      const bx = Math.floor(col / 3)
      const by = Math.floor(row / 3)
      const f = noise(seed, bx * 0.7 + t * 0.125, by * 0.7)
      const edge = col % 3 === 2 || row % 3 === 2
      if (edge) return 0
      return f > 0.66 ? 2 : f > 0.48 ? 1 : 0
    }
    case "rain": {
      // Falling drops, one per column at its own speed, with a fading tail.
      const speed = 0.6 + rand(seed, col) * 0.9
      const head = (rand(seed, col + 500) * rows + t * speed * 4) % (rows + 8)
      const tail = head - row
      return tail >= 0 && tail < 1 ? 2 : tail >= 1 && tail < 5 ? 1 : 0
    }
    case "bars": {
      // A spectrum analyser: bars jump on the beat and fall away.
      const band = Math.floor(col / 2)
      if (col % 2 === 1) return 0
      const kick = Math.exp(-(t % 1) * 3)
      const height = noise(seed, band * 0.45, t * 0.5) * 0.75 + kick * 0.25 * rand(seed, band)
      const fromBottom = 1 - (row + 1) / rows
      return fromBottom < height - 0.12 ? 1 : fromBottom < height ? 2 : 0
    }
    case "scan": {
      // A bright line sweeping down over faint interference.
      const y = (t / 4) % 1
      const d = Math.abs(v - y)
      if (d < 0.5 / rows) return 2
      if (d < 3 / rows && v < y) return 1
      return noise(seed, col / 3, row / 2 + t) > 0.78 ? 1 : 0
    }
    case "ripple": {
      // Drops landing at random points, each spreading a ring.
      let lit = 0
      for (let i = 0; i < 3; i++) {
        const drop = Math.floor(t / 2 + i / 3)
        const age = (t / 2 + i / 3) % 1
        const cx = rand(seed, drop * 3 + i)
        const cy = rand(seed, drop * 3 + i + 99)
        const d = Math.hypot(u - cx, (v - cy) * aspect)
        const edge = Math.abs(d - age * 0.6)
        if (edge < 0.02) lit = Math.max(lit, age < 0.6 ? 2 : 1)
        else if (edge < 0.05 && age < 0.4) lit = Math.max(lit, 1)
      }
      return lit
    }
    case "orbit": {
      // Bodies circling the centre at different radii and speeds.
      const x = u - 0.5
      const y = (v - 0.5) * aspect
      let lit = 0
      for (let i = 0; i < 4; i++) {
        const r = 0.08 + i * 0.09
        const a = t * ((Math.PI * 2) / (6 + i * 3)) * (i % 2 ? -1 : 1) + rand(seed, i) * 6.28
        const d = Math.hypot(x - Math.cos(a) * r, y - Math.sin(a) * r)
        if (d < 0.035) return 2
        if (Math.abs(Math.hypot(x, y) - r) < 0.006) lit = 1
      }
      return lit
    }
    case "checker": {
      // Tiles that flip on the beat, a wave rolling across them.
      const size = 4
      const bx = Math.floor(col / size)
      const by = Math.floor(row / size)
      const flip = Math.floor(t + bx * 0.25 + by * 0.25) % 2
      const on = (bx + by + flip) % 2 === 0
      const inner = col % size !== size - 1 && row % size !== size - 1
      if (!inner) return 0
      return on ? (rand(seed, bx * 31 + by) > 0.3 ? 2 : 1) : 0
    }
    case "wave": {
      // Stacked sine lines drifting sideways, like a tide chart.
      const lines = 4
      let lit = 0
      for (let i = 0; i < lines; i++) {
        const base = (i + 0.5) / lines
        const y = base + Math.sin(u * 6 + i * 1.7 + t * ((Math.PI * 2) / (8 + i * 2))) * 0.08
        const d = Math.abs(v - y)
        if (d < 0.6 / rows) return 2
        if (d < 1.6 / rows) lit = 1
      }
      return lit
    }
  }
}

export interface DrawOptions {
  cols: number
  /** 0..1: how awake the card is (hover raises it). */
  energy: number
  /** Pointer position over the card in 0..1, or null. */
  pointer: { x: number; y: number } | null
}

/** Paints one frame. `width` and `height` are in device pixels. */
export function drawLed(ctx: CanvasRenderingContext2D, width: number, height: number, look: Look, t: number, options: DrawOptions) {
  const { cols, energy, pointer } = options
  const cell = width / cols
  const rows = Math.ceil(height / cell)
  const radius = cell * 0.36
  ctx.fillStyle = look.palette.ground
  ctx.fillRect(0, 0, width, height)

  const paths = [new Path2D(), new Path2D(), new Path2D()]
  const glow = new Path2D()
  for (let row = 0; row < rows; row++) {
    for (let col = 0; col < cols; col++) {
      let lit = level(look, col, row, cols, rows, t)
      if (pointer) {
        // Dots near the pointer wake up, like a finger on a light table.
        // Measured in dots so a wide banner gets the same small touch as a card.
        const d = Math.hypot(col + 0.5 - pointer.x * cols, row + 0.5 - pointer.y * rows)
        if (d < 1.6) {
          glow.moveTo((col + 0.5) * cell + radius, (row + 0.5) * cell)
          glow.arc((col + 0.5) * cell, (row + 0.5) * cell, radius, 0, Math.PI * 2)
          continue
        }
        if (d < 3.2 && lit < 2) lit += 1
      }
      const x = (col + 0.5) * cell
      const y = (row + 0.5) * cell
      paths[lit].moveTo(x + radius, y)
      paths[lit].arc(x, y, radius, 0, Math.PI * 2)
    }
  }
  fillDots(ctx, paths, glow, look.palette, energy, cell)
}

/** Lights dots batched by level (off, dim, lit) plus any glowing under the pointer, the way every panel does. */
export function fillDots(ctx: CanvasRenderingContext2D, paths: Path2D[], glow: Path2D | null, palette: Palette, energy: number, cell: number) {
  ctx.globalAlpha = 0.14
  ctx.fillStyle = palette.dim
  ctx.fill(paths[0])
  ctx.globalAlpha = 0.7 + energy * 0.3
  ctx.fill(paths[1])
  ctx.globalAlpha = 0.8 + energy * 0.2
  ctx.fillStyle = palette.ink
  ctx.fill(paths[2])
  ctx.globalAlpha = 1
  if (!glow) return
  ctx.shadowColor = palette.ink
  ctx.shadowBlur = cell * 0.8
  ctx.fill(glow)
  ctx.shadowBlur = 0
}

/** One animation loop for every panel on screen. */
type Frame = (now: number) => void
const frames = new Set<Frame>()
let handle = 0
function tick(now: number) {
  frames.forEach((frame) => frame(now))
  handle = frames.size ? requestAnimationFrame(tick) : 0
}
export function onFrame(frame: Frame): () => void {
  frames.add(frame)
  if (!handle) handle = requestAnimationFrame(tick)
  return () => {
    frames.delete(frame)
    if (!frames.size && handle) {
      cancelAnimationFrame(handle)
      handle = 0
    }
  }
}
