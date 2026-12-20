/**
 * A vibe's colours as an app theme. The palette goes through the same
 * generator as album art, as if it were a cover mostly ground with a little
 * dim and ink, so contrast and room rules hold for vibes too.
 */
import { paletteFromPixels } from "@/lib/palette/extract"
import { generateTheme, REST_THEME, type Theme } from "@/lib/theme/generate"
import type { Look } from "./led"

const themes = new Map<string, Theme>()

function rgb(hex: string): [number, number, number] {
  const value = Number.parseInt(hex.slice(1), 16)
  return [(value >> 16) & 255, (value >> 8) & 255, value & 255]
}

export function themeForLook(look: Look): Theme {
  const key = `vibe:${look.palette.ground}${look.palette.dim}${look.palette.ink}`
  const cached = themes.get(key)
  if (cached) return cached
  const mix: [string, number][] = [[look.palette.ground, 50], [look.palette.dim, 30], [look.palette.ink, 20]]
  const pixels: number[] = []
  for (const [hex, count] of mix) {
    const [r, g, b] = rgb(hex)
    for (let i = 0; i < count; i++) pixels.push(r, g, b, 255)
  }
  const palette = paletteFromPixels(pixels)
  const theme = palette ? generateTheme(key, palette) : REST_THEME
  themes.set(key, theme)
  return theme
}

/** The adjacent themes and the position between them, including across the wrap. */
export function vibeBlendAt(position: number, count: number) {
  const start = Math.floor(position)
  const index = (start % count + count) % count
  return { from: index, to: (index + 1) % count, fraction: position - start, lowerSlot: start & 1 }
}
