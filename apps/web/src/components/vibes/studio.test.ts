import { describe, expect, it } from "vitest"
import { DEFAULT_CONFIG, parseConfig, parsePreview, parseStudio } from "@/lib/api/vibe-studio"
import { WHEEL, camelotNeighbours, configKey, curvePath, feelLabel, linePath, setFeel, suggestName, tempoSpan, toggle } from "./studio"

describe("Camelot wheel", () => {
  it("numbers majors and their relative minors like a DJ wheel", () => {
    expect(WHEEL.map((s) => s.number)).toEqual([1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12])
    expect(WHEEL.find((s) => s.number === 8)).toEqual({ number: 8, major: "C", minor: "Am" })
    expect(WHEEL.find((s) => s.number === 9)).toEqual({ number: 9, major: "G", minor: "Em" })
    expect(WHEEL.find((s) => s.number === 12)).toEqual({ number: 12, major: "E", minor: "D♭m" })
  })

  it("finds neighbours across the 12–1 seam and the relative key", () => {
    expect(camelotNeighbours("12A")).toEqual(["11A", "1A", "12B"])
    expect(camelotNeighbours("1B")).toEqual(["12B", "2B", "1A"])
    expect(camelotNeighbours("Am")).toEqual([])
  })
})

describe("paths", () => {
  it("draws a progression curve inside its box", () => {
    expect(curvePath([[0, -1], [1, 1]], 80, 32, 2)).toBe("M2 30L78 2")
    expect(curvePath([], 80, 32)).toBe("")
  })

  it("breaks the tempo line where a tempo is unknown", () => {
    const d = linePath([100, undefined, 110, 120], 100, 100, 100, 120, 0)
    expect(d.match(/M/g)).toHaveLength(2)
    expect(d.startsWith("M0 100")).toBe(true)
  })

  it("pads the tempo span and falls back without tempos", () => {
    expect(tempoSpan(undefined)).toEqual([90, 130])
    const [lo, hi] = tempoSpan({ candidates: 1, eligible: 1, profiled: 1, curve: [], sample: [{ key: "a", title: "", artist: "", familiar: true, at: 0, tempo: 120, targetTempo: 122 }] })
    expect(lo).toBeLessThan(120)
    expect(hi).toBeGreaterThan(122)
  })
})

describe("configuration", () => {
  it("names a vibe from what it asks for", () => {
    expect(suggestName(DEFAULT_CONFIG)).toBe("Custom vibe")
    expect(suggestName({ ...DEFAULT_CONFIG, moods: ["mellow"], genres: ["Jazz", "Soul", "Funk"], progression: { kind: "windDown" } })).toBe("Mellow Jazz & Soul wind down")
    expect(suggestName({ ...DEFAULT_CONFIG, tempo: { target: 124.4, tolerance: 6 } })).toBe("124 BPM")
  })

  it("compares configurations regardless of selection order", () => {
    expect(configKey({ ...DEFAULT_CONFIG, genres: ["B", "A"] })).toBe(configKey({ ...DEFAULT_CONFIG, genres: ["A", "B"] }))
  })

  it("toggles a choice and empties to any", () => {
    expect(toggle(undefined, "Jazz")).toEqual(["Jazz"])
    expect(toggle(["Jazz"], "Jazz")).toBeUndefined()
  })

  it("reads a configuration leniently", () => {
    expect(parseConfig(null)).toEqual(DEFAULT_CONFIG)
    expect(parseConfig({ harmonic: 4, discovery: -1, progression: { kind: "spiral" }, tempo: { target: 0 } })).toEqual({ ...DEFAULT_CONFIG, harmonic: 1 })
    expect(parseConfig({ tempo: { target: 120, tolerance: 5, halfTime: true }, key: "8A", genres: ["Jazz", 3] })).toMatchObject({
      tempo: { target: 120, tolerance: 5, halfTime: true }, key: "8A", genres: ["Jazz"],
    })
  })
})

describe("responses", () => {
  it("reads the studio and refuses a malformed one", () => {
    expect(() => parseStudio({})).toThrow()
    const studio = parseStudio({
      options: { tracks: 3, genres: [{ name: "Jazz", count: 3 }, { count: 2 }], moods: [], tempo: { coverage: 0.5, histogram: [1, 2], from: 60, step: 5 },
        keys: { coverage: 0.5, counts: { "8A": 2, bad: "x" } }, discovery: { available: false }, curves: { build: [[0, 0], [1, 1]] }, attribution: { tidal: true } },
      saved: [{ id: "v1", name: "Late", config: { harmonic: 0.9 } }, { id: "", name: "x" }],
    })
    expect(studio.options.genres).toEqual([{ name: "Jazz", count: 3 }])
    expect(studio.options.keys.counts).toEqual({ "8A": 2 })
    expect(studio.options.curves.build).toHaveLength(2)
    expect(studio.options.curves.waves).toEqual([])
    expect(studio.saved).toHaveLength(1)
    expect(studio.saved[0].config.harmonic).toBe(0.9)
  })

  it("shows Spotify discovery without TIDAL and preserves a retryable failure", () => {
    const studio = parseStudio({ options: { discovery: { available: true, spotify: true } }, saved: [] })
    expect(studio.options.discovery).toEqual({ available: true, spotify: true })
    expect(parsePreview({ eligible: 0, spotifyFailed: true }).spotifyFailed).toBe(true)
    expect(parsePreview({ eligible: 1 }).spotifyFailed).toBe(false)
  })

  it("reads a preview, keeping only known tempos and keys", () => {
    const preview = parsePreview({ eligible: 2, sample: [{ key: "a", title: "One", artist: "X", familiar: true, at: 0, tempo: 120, camelot: "8A" }, { key: "b", title: "Two", tempo: 0 }, { title: "no key" }] })
    expect(preview.sample).toHaveLength(2)
    expect(preview.sample[0]).toMatchObject({ tempo: 120, camelot: "8A" })
    expect(preview.sample[1].tempo).toBeUndefined()
  })
})

describe("feel", () => {
  it("names a target with a word", () => {
    expect(feelLabel("energy", 0)).toBe("Calm")
    expect(feelLabel("energy", 0.9)).toBe("Intense")
    expect(feelLabel("energy", 1)).toBe("Intense")
    expect(feelLabel("mood", 0.5)).toBe("Even")
  })

  it("sets and clears targets, dropping an empty feel", () => {
    const one = setFeel(undefined, "energy", 0.333)
    expect(one).toEqual({ energy: 0.33 })
    expect(setFeel(one, "mood", 0.8)).toEqual({ energy: 0.33, mood: 0.8 })
    expect(setFeel(one, "energy", undefined)).toBeUndefined()
  })

  it("reads feel from a saved configuration, ignoring junk", () => {
    expect(parseConfig({ feel: { energy: 1.4, mood: "x", acoustic: 0.2 } }).feel).toEqual({ energy: 1, acoustic: 0.2 })
    expect(parseConfig({}).feel).toBeUndefined()
  })

  it("names an untagged vibe by its energy", () => {
    expect(suggestName({ ...DEFAULT_CONFIG, feel: { energy: 0.1 } })).toBe("Calm")
  })
})
