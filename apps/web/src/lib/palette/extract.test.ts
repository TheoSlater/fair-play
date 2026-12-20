import { describe, expect, it } from "vitest"
import { COVERS } from "@/test/covers"
import { PaletteCache, cluster, composeRoom, oklabFromRgb, paletteFromPixels, pointsFromRgba } from "./extract"

describe("palette extraction (ported from palette.js)", () => {
  it("converts sRGB to OKLab like the reference matrices", () => {
    const [L, a, b] = oklabFromRgb(255, 255, 255)
    expect(L).toBeCloseTo(1, 3)
    expect(Math.abs(a) + Math.abs(b)).toBeLessThan(1e-3)
    expect(oklabFromRgb(0, 0, 0)[0]).toBeCloseTo(0, 6)
  })

  it("is deterministic", () => {
    const first = paletteFromPixels(COVERS.warmOrange)
    const second = paletteFromPixels(COVERS.warmOrange)
    expect(first).toEqual(second)
  })

  it("finds the cover's hues and their shares", () => {
    const palette = paletteFromPixels(COVERS.warmOrange)
    expect(palette).not.toBeNull()
    const clusters = palette?.clusters ?? []
    const largest = clusters.slice().sort((a, b) => b.share - a.share)[0]
    expect(largest.share).toBeGreaterThan(0.5)
    expect(largest.h).toBeGreaterThan(30)
    expect(largest.h).toBeLessThan(80)
    expect(clusters.reduce((s, c) => s + c.share, 0)).toBeCloseTo(1, 5)
  })

  it("marks monochrome art as neutral and keeps its room grey", () => {
    const palette = paletteFromPixels(COVERS.monochrome)
    expect(palette?.room.neutral).toBe(true)
    for (const pool of palette?.room.pools ?? []) expect(pool.solid).toMatch(/oklch\([\d.]+% 0\.0[01]\d /)
  })

  it("keeps room lightness inside the legacy 20 to 45 percent band", () => {
    for (const data of [COVERS.warmOrange, COVERS.nearWhite, COVERS.neon, COVERS.black]) {
      const room = paletteFromPixels(data)?.room
      for (const pool of room?.pools ?? []) {
        const L = Number(/oklch\(([\d.]+)%/.exec(pool.solid)?.[1])
        expect(L).toBeGreaterThanOrEqual(20)
        expect(L).toBeLessThanOrEqual(45)
      }
    }
  })

  it("returns null when the art is (nearly) transparent", () => {
    expect(paletteFromPixels(COVERS.transparent)).toBeNull()
    expect(cluster([])).toEqual([])
  })

  it("composes four pools from a single-colour cover", () => {
    const room = composeRoom(cluster(pointsFromRgba(COVERS.black)))
    expect(room.pools).toHaveLength(4)
  })
})

describe("PaletteCache", () => {
  it("is bounded and forgets the oldest entry first", () => {
    const cache = new PaletteCache(2)
    cache.set("a", null)
    cache.set("b", null)
    cache.set("c", null)
    expect(cache.has("a")).toBe(false)
    expect(cache.has("b") && cache.has("c")).toBe(true)
    expect(cache.size).toBe(2)
  })

  it("remembers failures as null so a broken cover isn't resampled", () => {
    const cache = new PaletteCache()
    cache.set("broken", null)
    expect(cache.get("broken")).toBeNull()
    expect(cache.get("unknown")).toBeUndefined()
  })
})
