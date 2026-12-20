/**
 * Perceptual colour helpers: OKLab/OKLCH, sRGB gamut mapping and WCAG contrast.
 * Every theme colour is chosen in OKLCH and checked as the sRGB colour a
 * browser will actually paint.
 */
export type Lab = [number, number, number]

export interface Oklch {
  l: number
  c: number
  h: number
  /** 0 to 1; omitted means opaque. */
  alpha?: number
}

export const clamp = (v: number, lo: number, hi: number): number => Math.min(hi, Math.max(lo, v))

export function hueOf(lab: Lab): number {
  const h = (Math.atan2(lab[2], lab[1]) * 180) / Math.PI
  return h < 0 ? h + 360 : h
}

/** The legacy palette.js string format, e.g. `oklch(32.0% 0.080 41.2 / 0)`. */
export function formatOklch(L: number, C: number, h: number, alpha?: number): string {
  return `oklch(${(L * 100).toFixed(1)}% ${C.toFixed(3)} ${h.toFixed(1)}${alpha === undefined ? "" : " / " + alpha})`
}

export const css = (color: Oklch): string => formatOklch(color.l, color.c, color.h, color.alpha)

export function oklchToLab({ l, c, h }: Oklch): Lab {
  const rad = (h * Math.PI) / 180
  return [l, c * Math.cos(rad), c * Math.sin(rad)]
}

/** OKLab to linear-light sRGB (may fall outside 0 to 1 when out of gamut). */
export function labToLinearSrgb([L, a, b]: Lab): [number, number, number] {
  const l = (L + 0.3963377774 * a + 0.2158037573 * b) ** 3
  const m = (L - 0.1055613458 * a - 0.0638541728 * b) ** 3
  const s = (L - 0.0894841775 * a - 1.291485548 * b) ** 3
  return [
    4.0767416621 * l - 3.3077115913 * m + 0.2309699292 * s,
    -1.2684380046 * l + 2.6097574011 * m - 0.3413193965 * s,
    -0.0041960863 * l - 0.7034186147 * m + 1.707614701 * s,
  ]
}

const EPS = 1e-4
const inGamut = (rgb: [number, number, number]): boolean => rgb.every((v) => v >= -EPS && v <= 1 + EPS)

/** Keep lightness and hue; reduce chroma until the colour is displayable in sRGB. */
export function toGamut(color: Oklch): Oklch {
  if (inGamut(labToLinearSrgb(oklchToLab(color)))) return color
  let lo = 0
  let hi = color.c
  for (let i = 0; i < 18; i++) {
    const mid = (lo + hi) / 2
    if (inGamut(labToLinearSrgb(oklchToLab({ ...color, c: mid })))) lo = mid
    else hi = mid
  }
  return { ...color, c: lo }
}

/** WCAG relative luminance of an opaque OKLCH colour (after gamut mapping). */
export function luminance(color: Oklch): number {
  const [r, g, b] = labToLinearSrgb(oklchToLab(toGamut(color))).map((v) => clamp(v, 0, 1))
  return 0.2126 * r + 0.7152 * g + 0.0722 * b
}

export function contrast(a: Oklch, b: Oklch): number {
  const la = luminance(a)
  const lb = luminance(b)
  return (Math.max(la, lb) + 0.05) / (Math.min(la, lb) + 0.05)
}

/** Composite a translucent colour over an opaque one (in OKLab, close enough for contrast checks). */
export function over(top: Oklch, bottom: Oklch): Oklch {
  const alpha = top.alpha ?? 1
  const t = oklchToLab(top)
  const u = oklchToLab(bottom)
  const mix = (i: 0 | 1 | 2) => t[i] * alpha + u[i] * (1 - alpha)
  const mixed: Lab = [mix(0), mix(1), mix(2)]
  return { l: mixed[0], c: Math.hypot(mixed[1], mixed[2]), h: hueOf(mixed) }
}

/**
 * Move `fg` lightness away from every background until it reaches `ratio`
 * against all of them. Chroma is reduced as lightness approaches the ends,
 * so the hue survives but never at the cost of legibility.
 */
export function ensureContrast(fg: Oklch, backgrounds: Oklch[], ratio: number, direction: "lighter" | "darker"): Oklch {
  const meets = (c: Oklch) => backgrounds.every((bg) => contrast(c, bg) >= ratio)
  let candidate = toGamut(fg)
  const step = direction === "lighter" ? 0.01 : -0.01
  for (let i = 0; i < 120 && !meets(candidate); i++) {
    const l = clamp(candidate.l + step, 0, 1)
    const headroom = direction === "lighter" ? 1 - l : l
    candidate = toGamut({ ...candidate, l, c: Math.min(candidate.c, headroom * 0.6) })
    if (l === 0 || l === 1) break
  }
  return candidate
}

/** Parse the oklch() strings this app writes (`oklch(32% 0.08 41 / 0.5)`, `oklch(0.145 0 0)`). */
export function parseOklch(value: string): Oklch | null {
  const match = /^oklch\(\s*([\d.]+)(%?)\s+([\d.]+)\s+([\d.]+)\s*(?:\/\s*([\d.]+)(%?))?\s*\)$/.exec(value.trim())
  if (!match) return null
  const l = Number(match[1]) / (match[2] ? 100 : 1)
  const alpha = match[5] === undefined ? undefined : Number(match[5]) / (match[6] ? 100 : 1)
  return { l, c: Number(match[3]), h: Number(match[4]), ...(alpha === undefined ? {} : { alpha }) }
}
