import { describe, expect, it } from "vitest"
import { DEFAULT_CONFIG } from "@/lib/api/vibe-studio"
import { TERMS, describeConfig, readIntent, retune, toggleTerm, toggleWord, tuningFor, withTuning } from "./studio-intent"

const options = {
  genres: [{ name: "Jazz", count: 40 }, { name: "Deep House", count: 30 }, { name: "House", count: 50 }, { name: "Soul", count: 20 }, { name: "Pop", count: 25 }],
  moods: [{ name: "groovy", count: 9 }, { name: "mellow", count: 6 }],
  discovery: { available: true },
}
const term = (id: string) => {
  const found = TERMS.find((t) => t.id === id)
  if (!found) throw new Error(id)
  return found
}

describe("readIntent", () => {
  it("reads the way people talk about music", () => {
    const { config, terms } = readIntent("Something groovy, fairly chilled, jazzy, but with a bit of movement", options)
    expect(config.genres).toEqual(["Jazz"])
    expect(config.moods).toEqual(["groovy"])
    expect(config.progression.kind).toBe("waves")
    expect(config.feel?.danceability).toBe(0.8)
    // "fairly" chilled sits between chilled (0.22) and neutral.
    expect(config.feel?.energy).toBe(0.36)
    expect([...terms].sort()).toEqual(["chilled", "groovy", "movement"])
  })

  it("strengthens, softens and turns words", () => {
    expect(readIntent("very chilled", options).config.feel?.energy).toBe(0.08)
    expect(readIntent("a bit lively", options).config.feel?.energy).toBe(0.58)
    const turned = readIntent("nothing too intense", options)
    expect(turned.config.feel?.energy).toBe(0.32)
    expect(turned.terms.has("driving")).toBe(false)
  })

  it("keeps a turn inside its clause", () => {
    expect(readIntent("no vocals, groovy", options).config.feel?.danceability).toBe(0.8)
  })

  it("prefers a library genre over the words inside it", () => {
    const { config, terms } = readIntent("deep house", options)
    expect(config.genres).toEqual(["Deep House"])
    expect(terms.has("moody")).toBe(false)
  })

  it("lets a genre that is also a sound count as both", () => {
    const { config, terms } = readIntent("electronic", { ...options, genres: [...options.genres, { name: "Electronic", count: 9 }] })
    expect(config.genres).toEqual(["Electronic"])
    expect(terms.has("electronic")).toBe(true)
    expect(config.feel?.acoustic).toBe(0.1)
  })

  it("finds genres from their adjectives", () => {
    expect(readIntent("soulful and poppy", options).config.genres).toEqual(["Soul", "Pop"])
    expect(readIntent("housey", options).config.genres).toEqual(["House"])
  })

  it("averages several words on one dimension", () => {
    expect(readIntent("bright but wistful", options).config.feel?.mood).toBe(0.49)
  })

  it("reads tempo, key and time of day", () => {
    const { config } = readIntent("122 bpm in A minor, winding down", options)
    expect(config.tempo).toEqual({ target: 122, tolerance: 6 })
    expect(config.key).toBe("8A")
    expect(config.progression.kind).toBe("windDown")
    expect(readIntent("in C major", options).config.key).toBe("8B")
    expect(readIntent("start in 5A", options).config.key).toBe("5A")
  })

  it("leaves discovery out when it isn't possible", () => {
    expect(readIntent("something new", { ...options, discovery: { available: false } }).config.discovery).toBe(0)
    expect(readIntent("something new", options).config.discovery).toBe(0.35)
  })

  it("gives the default for nothing", () => {
    expect(readIntent("", options).config).toEqual(DEFAULT_CONFIG)
  })
})

describe("chips edit the description", () => {
  it("adds and removes a term's word", () => {
    expect(toggleTerm("", term("groovy"), true)).toBe("Groovy")
    expect(toggleTerm("jazzy", term("groovy"), true)).toBe("jazzy, groovy")
    expect(toggleTerm("jazzy, really groovy", term("groovy"), false)).toBe("jazzy")
    expect(toggleTerm("funky and warm", term("groovy"), false)).toBe("and warm")
  })

  it("swaps within an exclusive group", () => {
    expect(toggleTerm("fairly chilled, jazzy", term("lively"), true)).toBe("jazzy, lively")
  })

  it("adds and removes library words", () => {
    expect(toggleWord("groovy", "Jazz", true)).toBe("groovy, jazz")
    expect(toggleWord("groovy, jazz", "Jazz", false)).toBe("groovy")
  })
})

describe("tuning", () => {
  it("lays hand changes over the words and recovers them", () => {
    const words = readIntent("chilled, groovy", options).config
    const tuned = withTuning(words, { feel: { energy: 0.5 }, variety: 0.2 })
    expect(tuned.feel).toEqual({ energy: 0.5, danceability: 0.8 })
    expect(tuned.variety).toBe(0.2)
    expect(withTuning(words, tuningFor(tuned, words))).toEqual(tuned)
  })
})

describe("describeConfig", () => {
  it("says what a config plays in words", () => {
    expect(describeConfig(readIntent("groovy, fairly chilled, jazzy", options).config)).toBe("Chilled groovy jazz")
    expect(describeConfig(DEFAULT_CONFIG)).toBe("")
    // A word already said isn't said twice, whether it came as a genre or a tag.
    expect(describeConfig(readIntent("groovy, electronic", { ...options, genres: [{ name: "Electronic", count: 1 }] }).config)).toBe("Groovy electronic")
  })
})

describe("retune", () => {
  it("lets new words win over a hand setting on the same dimension", () => {
    const before = readIntent("chilled", options).config
    const after = readIntent("lively", options).config
    const tuning = { feel: { energy: 0.5, mood: 0.7 }, variety: 0.2 }
    expect(retune(tuning, before, after)).toEqual({ feel: { mood: 0.7 }, variety: 0.2 })
  })

  it("keeps a cleared feel cleared", () => {
    const words = readIntent("chilled, groovy", options).config
    expect(withTuning(words, { feel: { energy: null } }).feel).toEqual({ danceability: 0.8 })
  })
})
