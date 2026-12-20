import { readFileSync } from "node:fs"
import { resolve } from "node:path"
import { describe, expect, it } from "vitest"
import { paletteFromPixels } from "@/lib/palette/extract"
import { COVERS } from "@/test/covers"
import { contrast, ensureContrast, luminance, parseOklch, toGamut, type Oklch } from "./color"
import { PRESET_DARK, REST_THEME, TOKEN_NAMES, contrastReport, generateTheme, type Theme } from "./generate"

const parse = (value: string): Oklch => {
  const color = parseOklch(value)
  if (!color) throw new Error("Unparseable colour " + value)
  return color
}

function themeFor(name: keyof typeof COVERS): Theme {
  const palette = paletteFromPixels(COVERS[name])
  if (!palette) throw new Error("No palette for " + name)
  return generateTheme(name, palette)
}

const hueOfToken = (theme: Theme, token: "primary" | "background" | "accent") => parse(theme.tokens[token]).h
const chromaOfToken = (theme: Theme, token: keyof Theme["tokens"]) => parse(theme.tokens[token]).c

describe("colour maths", () => {
  it("matches known WCAG ratios", () => {
    expect(contrast({ l: 1, c: 0, h: 0 }, { l: 0, c: 0, h: 0 })).toBeCloseTo(21, 0)
    expect(luminance({ l: 1, c: 0, h: 0 })).toBeCloseTo(1, 3)
  })

  it("maps out-of-gamut colours by reducing chroma only", () => {
    const mapped = toGamut({ l: 0.9, c: 0.4, h: 140 })
    expect(mapped.l).toBe(0.9)
    expect(mapped.h).toBe(140)
    expect(mapped.c).toBeLessThan(0.4)
  })

  it("pushes a foreground until it reaches the target", () => {
    const bg = { l: 0.4, c: 0.1, h: 30 }
    const fg = ensureContrast({ l: 0.5, c: 0.1, h: 30 }, [bg], 4.5, "lighter")
    expect(contrast(fg, bg)).toBeGreaterThanOrEqual(4.5)
  })

  it("parses both oklch spellings", () => {
    expect(parseOklch("oklch(32.0% 0.080 41.2 / 0)")).toEqual({ l: 0.32, c: 0.08, h: 41.2, alpha: 0 })
    expect(parseOklch("oklch(1 0 0 / 10%)")).toEqual({ l: 1, c: 0, h: 0, alpha: 0.1 })
    expect(parseOklch("red")).toBeNull()
  })
})

describe("artwork theme", () => {
  it("defines every shadcn token", () => {
    const theme = themeFor("warmOrange")
    for (const name of TOKEN_NAMES) expect(parseOklch(theme.tokens[name])).not.toBeNull()
  })

  it("turns a warm orange cover into a warm room", () => {
    const theme = themeFor("warmOrange")
    expect(theme.kind).toBe("colour")
    for (const token of ["primary", "background", "accent"] as const) {
      expect(hueOfToken(theme, token)).toBeGreaterThan(20)
      expect(hueOfToken(theme, token)).toBeLessThan(90)
    }
  })

  it("turns a blue cover into a cool room with the same structure", () => {
    const warm = themeFor("warmOrange")
    const blue = themeFor("coolBlue")
    expect(hueOfToken(blue, "primary")).toBeGreaterThan(220)
    expect(hueOfToken(blue, "primary")).toBeLessThan(290)
    // Same lightness ladder: only colour changes, hierarchy doesn't.
    const L = (t: Theme, n: keyof Theme["tokens"]) => parse(t.tokens[n]).l
    for (const [low, high] of [["background", "card"], ["card", "popover"], ["popover", "secondary"], ["secondary", "accent"]] as const) {
      expect(L(warm, low)).toBeLessThan(L(warm, high))
      expect(L(blue, low)).toBeLessThan(L(blue, high))
    }
  })

  it("keeps monochrome art restrained", () => {
    const theme = themeFor("monochrome")
    expect(theme.kind).toBe("neutral")
    for (const name of TOKEN_NAMES.filter((n) => n !== "destructive")) expect(chromaOfToken(theme, name)).toBeLessThanOrEqual(0.015)
  })

  it("never lets a neon cover produce blinding surfaces", () => {
    const theme = themeFor("neon")
    for (const name of ["background", "card", "popover", "secondary", "muted", "accent", "sidebar"] as const) {
      expect(parse(theme.tokens[name]).l).toBeLessThan(0.36)
      expect(chromaOfToken(theme, name)).toBeLessThanOrEqual(0.07)
    }
    expect(chromaOfToken(theme, "primary")).toBeLessThanOrEqual(0.09)
  })

  it.each(Object.keys(COVERS).filter((k) => k !== "transparent"))("meets every contrast target for %s", (name) => {
    const theme = themeFor(name as keyof typeof COVERS)
    for (const { pair, ratio, target } of contrastReport(theme, parse)) {
      expect(ratio, pair).toBeGreaterThanOrEqual(target)
    }
  })

  it("keeps PRESET_DARK identical to the preset's .dark block in index.css", () => {
    const cssText = readFileSync(resolve(import.meta.dirname, "../../index.css"), "utf8")
    const block = /\.dark\s*\{([^}]*)\}/.exec(cssText)?.[1] ?? ""
    const declared = Object.fromEntries(Array.from(block.matchAll(/--([\w-]+):\s*([^;]+);/g), (m) => [m[1], m[2].trim()]))
    for (const name of TOKEN_NAMES) expect(PRESET_DARK[name], name).toBe(declared[name])
    expect(REST_THEME.kind).toBe("rest")
  })
})
