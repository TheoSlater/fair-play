/**
 * Artwork palette -> shadcn semantic tokens.
 *
 * Sampled colours are never assigned to components directly. The clusters
 * give three hues and their strength:
 *   base  the dominant (largest) cluster: grounds, cards, borders
 *   lead  the most characterful cluster (area weighted by chroma): primary,
 *         accent, ring, active indicators
 *   side  the next distinct cluster: the queue rail (sidebar tokens), a
 *         restrained complementary colour
 * Each token then gets a lightness from a fixed dark-room ladder and a chroma
 * capped for its role, and every foreground is pushed until it meets WCAG
 * contrast against every surface it sits on. Monochrome covers collapse to a
 * near-neutral theme; no artwork means the preset's own dark theme.
 */
import { brightnessOf, dominantOf, isNeutral, rankedPicks, type ArtworkPalette, type RoomPalette } from "@/lib/palette/extract"
import { clamp, contrast, css, ensureContrast, toGamut, type Oklch } from "./color"

export const TOKEN_NAMES = [
  "background", "foreground",
  "card", "card-foreground",
  "popover", "popover-foreground",
  "primary", "primary-foreground",
  "secondary", "secondary-foreground",
  "muted", "muted-foreground",
  "accent", "accent-foreground",
  "destructive",
  "border", "input", "ring",
  "chart-1", "chart-2", "chart-3", "chart-4", "chart-5",
  "sidebar", "sidebar-foreground",
  "sidebar-primary", "sidebar-primary-foreground",
  "sidebar-accent", "sidebar-accent-foreground",
  "sidebar-border", "sidebar-ring",
] as const

export type TokenName = (typeof TOKEN_NAMES)[number]
export type ThemeTokens = Record<TokenName, string>

export interface Theme {
  /** "rest" for the preset theme, otherwise the artwork key. */
  key: string
  kind: "rest" | "colour" | "neutral"
  tokens: ThemeTokens
  room: RoomPalette
}

/** Contrast targets, checked in tests for every generated theme. */
export const CONTRAST = { text: 7, mutedText: 4.5, onPrimary: 4.5, destructive: 4.5, ring: 3 } as const

/**
 * The preset's dark theme (shadcn preset b4VkwO8yw6, maia / neutral), exactly
 * as `shadcn init` wrote it to src/index.css. Fair Play is a dark room, so this
 * is the resting theme when there is no artwork. A test keeps it in sync.
 */
export const PRESET_DARK: ThemeTokens = {
  background: "oklch(0.145 0 0)",
  foreground: "oklch(0.985 0 0)",
  card: "oklch(0.205 0 0)",
  "card-foreground": "oklch(0.985 0 0)",
  popover: "oklch(0.205 0 0)",
  "popover-foreground": "oklch(0.985 0 0)",
  primary: "oklch(0.922 0 0)",
  "primary-foreground": "oklch(0.205 0 0)",
  secondary: "oklch(0.269 0 0)",
  "secondary-foreground": "oklch(0.985 0 0)",
  muted: "oklch(0.269 0 0)",
  "muted-foreground": "oklch(0.708 0 0)",
  accent: "oklch(0.269 0 0)",
  "accent-foreground": "oklch(0.985 0 0)",
  destructive: "oklch(0.704 0.191 22.216)",
  border: "oklch(1 0 0 / 10%)",
  input: "oklch(1 0 0 / 15%)",
  ring: "oklch(0.556 0 0)",
  "chart-1": "oklch(0.87 0 0)",
  "chart-2": "oklch(0.556 0 0)",
  "chart-3": "oklch(0.439 0 0)",
  "chart-4": "oklch(0.371 0 0)",
  "chart-5": "oklch(0.269 0 0)",
  sidebar: "oklch(0.205 0 0)",
  "sidebar-foreground": "oklch(0.985 0 0)",
  "sidebar-primary": "oklch(0.488 0.243 264.376)",
  "sidebar-primary-foreground": "oklch(0.985 0 0)",
  "sidebar-accent": "oklch(0.269 0 0)",
  "sidebar-accent-foreground": "oklch(0.985 0 0)",
  "sidebar-border": "oklch(1 0 0 / 10%)",
  "sidebar-ring": "oklch(0.556 0 0)",
}

/** The resting room: the preset's neutral ground with soft achromatic pools. */
export const REST_ROOM: RoomPalette = {
  base: "oklch(14.5% 0.000 0.0)",
  pools: [0.27, 0.23, 0.21, 0.25].map((l) => ({
    solid: `oklch(${(l * 100).toFixed(1)}% 0.000 0.0)`,
    clear: `oklch(${(l * 100).toFixed(1)}% 0.000 0.0 / 0)`,
  })),
  neutral: true,
}

export const REST_THEME: Theme = { key: "rest", kind: "rest", tokens: PRESET_DARK, room: REST_ROOM }

export function generateTheme(key: string, palette: ArtworkPalette): Theme {
  const { clusters } = palette
  const neutral = isNeutral(clusters)
  const dominant = dominantOf(clusters)
  const picks = rankedPicks(clusters)
  const lead = picks[0]
  const side = picks[1]
  const lift = clamp((brightnessOf(clusters) - 0.55) / 0.35, 0, 1)

  // Chroma budgets per role. Monochrome art keeps only a whisper of its cast.
  const baseC = neutral ? Math.min(dominant.C, 0.008) : clamp(dominant.C * 0.35, 0.01, 0.045)
  const leadC = neutral ? Math.min(lead.C, 0.012) : clamp(lead.C * 0.7, 0.03, 0.1)
  const sideC = neutral ? baseC : clamp(side.C * 0.35, 0.01, 0.05)
  const at = (l: number, c: number, h: number): Oklch => toGamut({ l: clamp(l, 0, 1), c, h })

  // The ground ladder: dark enough that light ink always reads, lifted a little for bright covers.
  const bgL = clamp(0.15 + dominant.L * 0.05 + lift * 0.03, 0.14, 0.21)
  const background = at(bgL, baseC, dominant.h)
  const card = at(bgL + 0.035, baseC * 1.1, dominant.h)
  const popover = at(bgL + 0.05, baseC, dominant.h)
  const secondary = at(bgL + 0.085, baseC * 1.2, dominant.h)
  const muted = at(bgL + 0.065, baseC, dominant.h)
  const accent = at(bgL + 0.11, Math.min(leadC * 0.6, 0.065), lead.h)
  const border = at(bgL + 0.13, baseC * 1.2, dominant.h)
  const input = at(bgL + 0.16, baseC * 1.2, dominant.h)
  const sidebar = at(bgL + 0.03, sideC, side.h)
  const sidebarAccent = at(bgL + 0.1, Math.min(sideC * 1.5, 0.06), side.h)
  const surfaces = [background, card, popover, secondary, muted, accent, sidebar, sidebarAccent]

  const foreground = ensureContrast(at(0.97, Math.min(baseC * 0.4, 0.012), dominant.h), surfaces, CONTRAST.text, "lighter")
  const mutedForeground = ensureContrast(at(0.76, Math.min(leadC * 0.25, 0.03), dominant.h), surfaces, CONTRAST.mutedText, "lighter")
  const primary = at(0.9 + lift * 0.03, Math.min(leadC * 0.8, 0.09), lead.h)
  const primaryForeground = ensureContrast(at(0.22, Math.min(leadC * 0.5, 0.05), lead.h), [primary], CONTRAST.onPrimary, "darker")
  const ring = ensureContrast(at(0.78, leadC, lead.h), [background, popover, card], CONTRAST.ring, "lighter")
  const destructive = ensureContrast(at(0.7, 0.17, 25), [background, card, popover], CONTRAST.destructive, "lighter")
  const charts = picks.slice(0, 4).map((c, i) => at(0.82 - i * 0.08, neutral ? Math.min(c.C, 0.012) : clamp(c.C * 0.8, 0.02, 0.14), c.h))

  const tokens: ThemeTokens = {
    background: css(background),
    foreground: css(foreground),
    card: css(card),
    "card-foreground": css(foreground),
    popover: css(popover),
    "popover-foreground": css(foreground),
    primary: css(primary),
    "primary-foreground": css(primaryForeground),
    secondary: css(secondary),
    "secondary-foreground": css(foreground),
    muted: css(muted),
    "muted-foreground": css(mutedForeground),
    accent: css(accent),
    "accent-foreground": css(foreground),
    destructive: css(destructive),
    border: css(border),
    input: css(input),
    ring: css(ring),
    "chart-1": css(charts[0]),
    "chart-2": css(charts[1]),
    "chart-3": css(charts[2]),
    "chart-4": css(charts[3]),
    "chart-5": css(at(0.5, baseC, dominant.h)),
    sidebar: css(sidebar),
    "sidebar-foreground": css(foreground),
    "sidebar-primary": css(primary),
    "sidebar-primary-foreground": css(primaryForeground),
    "sidebar-accent": css(sidebarAccent),
    "sidebar-accent-foreground": css(foreground),
    "sidebar-border": css(border),
    "sidebar-ring": css(ring),
  }
  return { key, kind: neutral ? "neutral" : "colour", tokens, room: palette.room }
}

/** For tests and the showcase: every foreground/background pair the UI relies on, with its ratio. */
export function contrastReport(theme: Theme, parse: (value: string) => Oklch): { pair: string; ratio: number; target: number }[] {
  const t = (name: TokenName) => parse(theme.tokens[name])
  const pairs: [TokenName, TokenName, number][] = [
    ["foreground", "background", CONTRAST.text],
    ["card-foreground", "card", CONTRAST.text],
    ["popover-foreground", "popover", CONTRAST.text],
    ["accent-foreground", "accent", CONTRAST.mutedText],
    ["secondary-foreground", "secondary", CONTRAST.mutedText],
    ["muted-foreground", "background", CONTRAST.mutedText],
    ["muted-foreground", "card", CONTRAST.mutedText],
    ["muted-foreground", "popover", CONTRAST.mutedText],
    ["muted-foreground", "sidebar", CONTRAST.mutedText],
    ["primary-foreground", "primary", CONTRAST.onPrimary],
    ["sidebar-accent-foreground", "sidebar-accent", CONTRAST.mutedText],
    ["destructive", "popover", CONTRAST.destructive],
    ["ring", "background", CONTRAST.ring],
  ]
  return pairs.map(([fg, bg, target]) => ({ pair: `${fg} on ${bg}`, ratio: contrast(t(fg), t(bg)), target }))
}
