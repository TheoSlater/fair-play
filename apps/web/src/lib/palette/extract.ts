/**
 * Artwork palette extraction, ported from the legacy public/palette.js.
 *
 * The algorithm is unchanged: sample the loaded, same-origin cover at 40 x 40,
 * convert opaque pixels to OKLab, cluster them with a small deterministic
 * k-means (K = 6, seeded from the mean and then farthest points), and drop
 * clusters under 1.5% of the image. `composeRoom` is the legacy mapping of
 * clusters to the ambient room; the semantic theme is built from the same
 * clusters in lib/theme/generate.ts.
 */
import { clamp, formatOklch, hueOf, type Lab } from "@/lib/theme/color"

export const SAMPLE = 40
export const K = 6

export interface Cluster {
  /** OKLab lightness, 0 to 1. */
  L: number
  /** OKLCH chroma. */
  C: number
  /** OKLCH hue in degrees. */
  h: number
  lab: Lab
  /** Share of sampled pixels, 0 to 1. */
  share: number
}

export interface RoomPalette {
  base: string
  pools: { solid: string; clear: string }[]
  neutral: boolean
}

export interface ArtworkPalette {
  clusters: Cluster[]
  room: RoomPalette
}

const toLinear = (channel: number): number => {
  const c = channel / 255
  return c <= 0.04045 ? c / 12.92 : ((c + 0.055) / 1.055) ** 2.4
}

/** sRGB bytes to OKLab (Björn Ottosson's matrices, as in palette.js). */
export function oklabFromRgb(r: number, g: number, b: number): Lab {
  const lr = toLinear(r), lg = toLinear(g), lb = toLinear(b)
  const l = Math.cbrt(0.4122214708 * lr + 0.5363325363 * lg + 0.0514459929 * lb)
  const m = Math.cbrt(0.2119034982 * lr + 0.6806995451 * lg + 0.1073969566 * lb)
  const s = Math.cbrt(0.0883024619 * lr + 0.2817188376 * lg + 0.6299787005 * lb)
  return [
    0.2104542553 * l + 0.793617785 * m - 0.0040720468 * s,
    1.9779984951 * l - 2.428592205 * m + 0.4505937099 * s,
    0.0259040371 * l + 0.7827717662 * m - 0.808675766 * s,
  ]
}

const dist = (p: Lab, q: Lab): number => (p[0] - q[0]) ** 2 + (p[1] - q[1]) ** 2 + (p[2] - q[2]) ** 2

/** Opaque pixels of RGBA data as OKLab points. */
export function pointsFromRgba(data: ArrayLike<number>): Lab[] {
  const points: Lab[] = []
  for (let i = 0; i + 3 < data.length; i += 4) {
    if (data[i + 3] > 127) points.push(oklabFromRgb(data[i], data[i + 1], data[i + 2]))
  }
  return points
}

export function cluster(points: Lab[]): Cluster[] {
  if (!points.length) return []
  // Deterministic seeding: the mean, then repeatedly the point farthest from all centres.
  const average = (i: 0 | 1 | 2) => points.reduce((sum, p) => sum + p[i], 0) / points.length
  const mean: Lab = [average(0), average(1), average(2)]
  const centres: Lab[] = [mean]
  while (centres.length < K) {
    let best = points[0]
    let bestDistance = -1
    for (const p of points) {
      const d = Math.min(...centres.map((c) => dist(p, c)))
      if (d > bestDistance) {
        bestDistance = d
        best = p
      }
    }
    centres.push([best[0], best[1], best[2]])
  }
  let assignment = new Array<number>(points.length).fill(0)
  for (let round = 0; round < 10; round++) {
    assignment = points.map((p) => {
      let bi = 0
      let bd = Infinity
      centres.forEach((c, i) => {
        const d = dist(p, c)
        if (d < bd) {
          bd = d
          bi = i
        }
      })
      return bi
    })
    centres.forEach((c, i) => {
      const members = points.filter((_, j) => assignment[j] === i)
      if (members.length) for (let a = 0; a < 3; a++) c[a] = members.reduce((s, p) => s + p[a], 0) / members.length
    })
  }
  return centres
    .map((c, i) => {
      const count = assignment.filter((a) => a === i).length
      return { L: c[0], C: Math.hypot(c[1], c[2]), h: hueOf(c), lab: c, share: count / points.length }
    })
    .filter((c) => c.share > 0.015)
}

export const isNeutral = (clusters: Cluster[]): boolean => clusters.reduce((s, c) => s + c.C * c.share, 0) < 0.035
export const brightnessOf = (clusters: Cluster[]): number => clusters.reduce((s, c) => s + c.L * c.share, 0)
export const dominantOf = (clusters: Cluster[]): Cluster => clusters.slice().sort((a, b) => b.share - a.share)[0]

/** Favour colour slightly over sheer area, but never let a speck lead. Distinct picks, padded to four. */
export function rankedPicks(clusters: Cluster[]): Cluster[] {
  const ranked = clusters.slice().sort((a, b) => b.share * (0.4 + b.C * 5) - a.share * (0.4 + a.C * 5))
  const picks: Cluster[] = []
  for (const c of ranked) if (picks.every((p) => dist(p.lab, c.lab) > 0.004)) picks.push(c)
  while (picks.length < 4) picks.push(picks[picks.length % Math.max(1, picks.length)])
  return picks
}

/** The legacy room mapping (palette.js compose), unchanged. */
export function composeRoom(clusters: Cluster[]): RoomPalette {
  const neutral = isNeutral(clusters)
  const dominant = dominantOf(clusters)
  const picks = rankedPicks(clusters)
  const chroma = (c: Cluster) => (neutral ? Math.min(c.C, 0.018) : Math.min(c.C * 0.8, 0.13))
  // A bright cover lifts the room toward the top of the band so it reads as lit, not as a slab on dark.
  const lift = clamp((brightnessOf(clusters) - 0.55) / 0.35, 0, 1)
  // Lightness stays inside 20 to 45 percent: rich, and light ink (and muted text) keeps 4.5:1 on it.
  const pools = picks.slice(0, 4).map((c, i) => {
    const L = clamp(0.22 + lift * 0.08 + c.L * (0.22 - lift * 0.06) - i * 0.012, 0.2, 0.42 + lift * 0.03)
    return { solid: formatOklch(L, chroma(c), c.h), clear: formatOklch(L, chroma(c), c.h, 0) }
  })
  const baseC = neutral ? Math.min(dominant.C, 0.01) : clamp(dominant.C * 0.4, 0.012, 0.05)
  const baseL = clamp(0.12 + dominant.L * 0.07 + lift * 0.04, 0.12, 0.23)
  return { base: formatOklch(baseL, baseC, dominant.h), pools, neutral }
}

/** Palette from RGBA pixels, or null when too few opaque pixels to judge. */
export function paletteFromPixels(data: ArrayLike<number>): ArtworkPalette | null {
  const points = pointsFromRgba(data)
  if (points.length <= 40) return null
  const clusters = cluster(points)
  if (!clusters.length) return null
  return { clusters, room: composeRoom(clusters) }
}

/** Sample a loaded same-origin image. Returns null if the canvas is tainted or unavailable. */
export function sampleImage(img: CanvasImageSource): Uint8ClampedArray | null {
  try {
    const canvas = document.createElement("canvas")
    canvas.width = canvas.height = SAMPLE
    const ctx = canvas.getContext("2d", { willReadFrequently: true })
    if (!ctx) return null
    ctx.drawImage(img, 0, 0, SAMPLE, SAMPLE)
    return ctx.getImageData(0, 0, SAMPLE, SAMPLE).data // throws if the image taints the canvas
  } catch {
    return null
  }
}

/** Bounded cache keyed by artwork URL, so a cover is only sampled once. */
export class PaletteCache {
  private readonly entries = new Map<string, ArtworkPalette | null>()
  private readonly limit: number
  constructor(limit = 80) {
    this.limit = limit
  }
  has(key: string): boolean {
    return this.entries.has(key)
  }
  get(key: string): ArtworkPalette | null | undefined {
    return this.entries.get(key)
  }
  set(key: string, palette: ArtworkPalette | null): void {
    if (this.entries.size >= this.limit && !this.entries.has(key)) {
      const oldest = this.entries.keys().next()
      if (!oldest.done) this.entries.delete(oldest.value)
    }
    this.entries.set(key, palette)
  }
  get size(): number {
    return this.entries.size
  }
}

export const paletteCache = new PaletteCache()

export function extractPalette(img: HTMLImageElement, key = img.currentSrc || img.src): ArtworkPalette | null {
  const cached = paletteCache.get(key)
  if (cached !== undefined) return cached
  const data = sampleImage(img)
  const palette = data ? paletteFromPixels(data) : null
  paletteCache.set(key, palette)
  return palette
}
