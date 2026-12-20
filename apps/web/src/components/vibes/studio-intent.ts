/**
 * Plain words to engine settings. People describe music the way they feel
 * it ("something groovy, fairly chilled, jazzy, with a bit of movement"),
 * not as BPM and keys. This reads a description against a small vocabulary
 * and the library's own genres and tags, and turns it into a VibeConfig.
 *
 * Each word nudges one or more dimensions (energy, positivity, danceability,
 * acoustic) toward a value; words around it soften ("fairly"), strengthen
 * ("very") or turn it ("not too"). Several words on one dimension average.
 * The chips in the studio are the same vocabulary: pressing one writes its
 * word into the description, so the text is the one source of truth.
 */
import { DEFAULT_CONFIG, type Feel, type Progression, type StudioOptions, type VibeConfig } from "@/lib/api/vibe-studio"

export type IntentGroup = "energy" | "mood" | "sound" | "movement" | "mix"

type Effect = Partial<Record<Feel, number>> & {
  progression?: Progression
  discovery?: number
  variety?: number
  harmonic?: number
}

export interface Term {
  id: string
  /** The chip's label; pressing the chip writes it into the description in lower case. */
  label: string
  group: IntentGroup
  /** Phrases that mean this term, lower case, matched on word boundaries. */
  phrases: string[]
  effect: Effect
  /** Only one term of an exclusive group is meant at a time (an energy level, a shape). */
  exclusive?: boolean
  /** Shown only when discovery is possible. */
  needsDiscovery?: boolean
}

export const TERMS: Term[] = [
  { id: "chilled", label: "Chilled", group: "energy", exclusive: true, effect: { energy: 0.22 },
    phrases: ["chilled", "chill", "chilled out", "chillout", "laid back", "laid-back", "mellow", "relaxed", "relaxing", "calm", "low key", "lazy", "sleepy", "quiet", "gentle", "soft", "slow"] },
  { id: "easy", label: "Easy", group: "energy", exclusive: true, effect: { energy: 0.4 },
    phrases: ["easy", "easygoing", "easy going", "unhurried", "light"] },
  { id: "lively", label: "Lively", group: "energy", exclusive: true, effect: { energy: 0.66 },
    phrases: ["lively", "upbeat", "bouncy", "perky", "energetic", "uptempo", "up-tempo", "fast", "busy"] },
  { id: "driving", label: "Driving", group: "energy", exclusive: true, effect: { energy: 0.86 },
    phrases: ["driving", "pumping", "banging", "intense", "punchy", "hype", "high energy", "hard", "heavy", "loud"] },

  { id: "warm", label: "Warm", group: "mood", effect: { mood: 0.62, acoustic: 0.55 }, phrases: ["warm", "cosy", "cozy", "soulful", "smooth"] },
  { id: "bright", label: "Bright", group: "mood", effect: { mood: 0.82 },
    phrases: ["bright", "happy", "sunny", "cheerful", "feel good", "feel-good", "uplifting", "joyful", "summery", "positive", "fun"] },
  { id: "dreamy", label: "Dreamy", group: "mood", effect: { mood: 0.55, danceability: 0.32, energy: 0.32 },
    phrases: ["dreamy", "hazy", "atmospheric", "spacey", "ethereal", "ambient", "washed out"] },
  { id: "moody", label: "Moody", group: "mood", effect: { mood: 0.28 },
    phrases: ["moody", "dark", "brooding", "nocturnal", "late night", "late-night", "night time", "night-time", "after hours", "deep"] },
  { id: "wistful", label: "Wistful", group: "mood", effect: { mood: 0.16 },
    phrases: ["wistful", "melancholy", "melancholic", "sad", "bittersweet", "rainy", "nostalgic", "blue"] },

  { id: "groovy", label: "Groovy", group: "sound", effect: { danceability: 0.8 },
    phrases: ["groovy", "groove", "grooves", "funky", "danceable", "dance", "swing", "swinging", "rhythmic", "head nodding", "head-nodding"] },
  { id: "floaty", label: "Floaty", group: "sound", effect: { danceability: 0.28 }, phrases: ["floaty", "floating", "drifting", "beatless", "free"] },
  { id: "acoustic", label: "Acoustic", group: "sound", effect: { acoustic: 0.82 },
    phrases: ["acoustic", "organic", "unplugged", "live instruments", "stripped back", "stripped-back"] },
  { id: "electronic", label: "Electronic", group: "sound", effect: { acoustic: 0.1 }, phrases: ["electronic", "synthy", "synths", "synth", "electric", "digital"] },

  { id: "steady", label: "Steady", group: "movement", exclusive: true, effect: { progression: "steady" }, phrases: ["steady", "consistent", "even", "level", "constant"] },
  { id: "movement", label: "A bit of movement", group: "movement", exclusive: true, effect: { progression: "waves" },
    phrases: ["a bit of movement", "some movement", "movement", "moving", "evolving", "ebb and flow", "ebbs and flows", "waves", "ups and downs", "peaks"] },
  { id: "building", label: "Building", group: "movement", exclusive: true, effect: { progression: "build" },
    phrases: ["building", "build up", "build-up", "builds", "build", "warm up", "warming up", "ramp up", "getting going", "crescendo", "morning"] },
  { id: "winding", label: "Winding down", group: "movement", exclusive: true, effect: { progression: "windDown" },
    phrases: ["winding down", "wind down", "wind-down", "cool down", "cooling down", "unwind", "come down", "end of the day", "end of day", "home time"] },
  { id: "smooth", label: "Seamless", group: "mix", effect: { harmonic: 0.85 }, phrases: ["seamless", "smooth mixing", "mixed", "dj", "in key", "blended"] },

  { id: "familiar", label: "Familiar", group: "mix", effect: { discovery: 0 }, phrases: ["familiar", "favourites", "favorites", "our music", "classics", "the usual"] },
  { id: "new", label: "Something new", group: "mix", needsDiscovery: true, effect: { discovery: 0.35 },
    phrases: ["something new", "new music", "new stuff", "discover", "discovery", "fresh", "surprise me", "something different"] },
  { id: "varied", label: "Varied", group: "mix", effect: { variety: 0.92 }, phrases: ["varied", "variety", "eclectic", "mix it up", "mixed bag", "all sorts"] },
  { id: "focused", label: "Focused", group: "mix", effect: { variety: 0.3, danceability: 0.45, energy: 0.38 },
    phrases: ["focused", "focus", "focussed", "work", "working", "concentrate", "concentration", "background", "study"] },
]

export const GROUP_LABELS: Record<IntentGroup, string> = { energy: "Energy", mood: "Mood", sound: "Sound", movement: "Shape", mix: "Mix" }

const STRONG = ["very", "really", "super", "proper", "properly", "extra", "so", "totally", "seriously"]
const SOFT = ["fairly", "quite", "slightly", "somewhat", "kinda", "kind of", "sort of", "a bit", "a little", "bit", "little", "mildly", "pretty", "semi"]
const NOT = ["not", "no", "nothing", "never", "without", "less", "isn't", "not too", "nothing too", "don't", "dont"]

export interface Reading {
  config: VibeConfig
  /** Terms the description uses, by id. */
  terms: Set<string>
  /** Library genres and tags the description names. */
  genres: string[]
  moods: string[]
}

const normalise = (text: string) => text.toLowerCase().replace(/[’']/g, "'").replace(/[;.!?/&+]+/g, ",").replace(/[^a-z0-9#♯♭', -]+/g, " ").replace(/\s*,\s*/g, ", ").replace(/\s+/g, " ").trim()
const escape = (s: string) => s.replace(/[.*+?^${}()|[\]\\]/g, "\\$&")
const wordRe = (phrase: string) => new RegExp(`(^|[^a-z0-9])${escape(phrase)}(?=$|[^a-z0-9])`, "g")

interface Hit { at: number; end: number; genre?: boolean }

/** Every place a phrase occurs, longest phrases first, never overlapping a longer one. */
function find(text: string, phrases: string[], taken: Hit[]): Hit[] {
  const hits: Hit[] = []
  for (const phrase of [...phrases].sort((a, b) => b.length - a.length)) {
    for (const m of text.matchAll(wordRe(phrase))) {
      const at = (m.index ?? 0) + m[1].length
      const end = at + phrase.length
      // A genre blocks words inside it ("deep" in "deep house") but not the same word: "electronic" is both.
      if ([...taken, ...hits].some((h) => at < h.end && end > h.at && !(h.genre && h.at === at && h.end === end))) continue
      hits.push({ at, end })
    }
  }
  return hits
}

/** How the words just before a hit change it: 1 as is, above 1 stronger, below softer, negative turned. */
function strengthBefore(text: string, at: number): number {
  // Only the words since the last comma, at most three: "no vocals, groovy" isn't "not groovy".
  const clause = text.slice(0, at).split(",").at(-1) ?? ""
  const words = clause.trim().split(" ").filter(Boolean).slice(-3)
  const before = words.join(" ")
  const has = (list: string[]) => list.some((w) => before === w || before.endsWith(` ${w}`) || (!w.includes(" ") && words.includes(w)))
  if (has(NOT)) return -0.5
  if (STRONG.some((w) => before === w || before.endsWith(` ${w}`))) return 1.5
  if (SOFT.some((w) => before === w || before.endsWith(` ${w}`) || (w.includes(" ") && before.includes(w)))) return 0.5
  return 1
}

/** What a genre-ish word may be made from: jazzy → jazz, funky → funk, soulful → soul, poppy → pop. */
function stems(word: string): string[] {
  if (word.endsWith("ful") || word.endsWith("ish")) return [word.slice(0, -3)]
  if (word.length > 4 && word.endsWith("y")) {
    const base = word.slice(0, -1)
    return /(.)\1$/.test(base) ? [base, base.slice(0, -1)] : [base]
  }
  return []
}

const clamp = (v: number, lo = 0.03, hi = 0.97) => Math.min(hi, Math.max(lo, v))
const round = (v: number) => Math.round(v * 100) / 100

/** Reads a description into engine settings, using the library's genres and tags where it names them. */
export function readIntent(description: string, options: Pick<StudioOptions, "genres" | "moods" | "discovery">): Reading {
  const text = normalise(description)
  const terms = new Set<string>()
  const taken: Hit[] = []
  const pulls: Record<Feel, number[]> = { energy: [], mood: [], danceability: [], acoustic: [] }
  let progression: Progression | undefined
  let discovery: number | undefined
  let variety: number | undefined
  let harmonic: number | undefined

  // Library genres first, so "deep house" isn't read as "deep" (moody).
  const genres: string[] = []
  const names = [...options.genres].sort((a, b) => b.name.length - a.name.length)
  for (const g of names) {
    const hits = find(text, [g.name.toLowerCase()], taken)
    if (hits.length) { genres.push(g.name); taken.push(...hits.map((h) => ({ ...h, genre: true }))) }
  }
  for (const word of text.split(/[ ,]+/)) {
    for (const root of stems(word).filter((r) => r.length >= 3)) {
      const exact = options.genres.find((g) => g.name.toLowerCase() === root)
      const named = exact ? [exact] : options.genres.filter((g) => g.name.toLowerCase().split(/[ -]/).includes(root)).slice(0, 3)
      for (const g of named) if (!genres.includes(g.name)) genres.push(g.name)
      if (named.length) break
    }
  }

  for (const term of TERMS) {
    if (term.needsDiscovery && !options.discovery.available) continue
    const hits = find(text, term.phrases, taken)
    if (!hits.length) continue
    taken.push(...hits)
    for (const hit of hits) {
      const strength = strengthBefore(text, hit.at)
      if (strength > 0) terms.add(term.id)
      for (const feel of ["energy", "mood", "danceability", "acoustic"] as Feel[]) {
        const v = term.effect[feel]
        if (v !== undefined) pulls[feel].push(clamp(0.5 + (v - 0.5) * strength))
      }
      if (strength > 0) {
        progression = term.effect.progression ?? progression
        discovery = term.effect.discovery ?? discovery
        variety = term.effect.variety ?? variety
        harmonic = term.effect.harmonic ?? harmonic
      }
    }
  }

  // Tags the library carries (crowd and TIDAL tone tags) count as moods too.
  const moods = options.moods.filter((m) => find(text, [m.name.toLowerCase()], []).length > 0).map((m) => m.name)

  const config: VibeConfig = { ...DEFAULT_CONFIG }
  const feel: Partial<Record<Feel, number>> = {}
  for (const [name, values] of Object.entries(pulls) as [Feel, number[]][]) {
    if (values.length) feel[name] = round(values.reduce((a, b) => a + b, 0) / values.length)
  }
  if (Object.keys(feel).length) config.feel = feel
  if (genres.length) config.genres = genres
  if (moods.length) config.moods = moods
  if (progression) config.progression = { kind: progression }
  if (discovery !== undefined) config.discovery = discovery
  if (variety !== undefined) config.variety = variety
  if (harmonic !== undefined) config.harmonic = harmonic

  const bpm = /\b(\d{2,3})\s?bpm\b/.exec(text)
  if (bpm && Number(bpm[1]) >= 50 && Number(bpm[1]) <= 220) config.tempo = { target: Number(bpm[1]), tolerance: 6 }
  const key = /\b(1[0-2]|[1-9])([ab])\b/.exec(text) ?? /\b(?:in )([a-g])(#|♯|b|♭)? ?(minor|major|min|maj|m)\b/.exec(text)
  if (key) config.key = keyCode(key)

  return { config, terms, genres, moods }
}

const PITCH: Record<string, number> = { c: 0, d: 2, e: 4, f: 5, g: 7, a: 9, b: 11 }

function keyCode(m: RegExpExecArray): string | undefined {
  if (/^\d/.test(m[1])) return `${m[1]}${m[2].toUpperCase()}`
  const pc = (PITCH[m[1]] + (m[2] === "#" || m[2] === "♯" ? 1 : m[2] === "b" || m[2] === "♭" ? -1 : 0) + 12) % 12
  const minor = m[3].startsWith("m") && m[3] !== "maj" && m[3] !== "major"
  // Camelot: majors are 8B at C, stepping a fifth per number; a minor sits on its relative major's number.
  const major = minor ? (pc + 3) % 12 : pc
  const number = ((7 * major) % 12 + 7) % 12 + 1
  return `${number}${minor ? "A" : "B"}`
}

/** Settings changed by hand in Fine tune, laid over what the words give. */
/** A feel set to null was cleared by hand: the words don't bring it back. */
export type Tuning = Partial<Omit<VibeConfig, "version" | "words" | "feel">> & { feel?: Partial<Record<Feel, number | null>> }

export function withTuning(config: VibeConfig, tuning: Tuning): VibeConfig {
  const { feel: tunedFeel, ...rest } = tuning
  const out: VibeConfig = { ...config, ...rest }
  if (tunedFeel !== undefined || config.feel !== undefined) {
    const feel: Partial<Record<Feel, number | null | undefined>> = { ...config.feel, ...tunedFeel }
    const kept: Partial<Record<Feel, number>> = {}
    for (const [k, v] of Object.entries(feel)) if (typeof v === "number") kept[k as Feel] = v
    out.feel = Object.keys(kept).length ? kept : undefined
  }
  for (const k of Object.keys(out) as (keyof VibeConfig)[]) if (out[k] === undefined) delete out[k]
  return out
}

/** What a hand-made config adds to what the words give: the tuning that reproduces it. */
export function tuningFor(target: VibeConfig, words: VibeConfig): Tuning {
  const tuning: Tuning = {}
  const same = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null)
  for (const k of ["genres", "moods", "tempo", "harmonic", "key", "progression", "discovery", "variety"] as const) {
    if (!same(target[k], words[k])) Object.assign(tuning, { [k]: target[k] })
  }
  const feel: Partial<Record<Feel, number | null>> = {}
  for (const f of ["energy", "mood", "danceability", "acoustic"] as Feel[]) {
    if (!same(target.feel?.[f], words.feel?.[f])) feel[f] = target.feel?.[f] ?? null
  }
  if (Object.keys(feel).length) tuning.feel = feel
  return tuning
}

/** The description with a chip's word added or taken out. */
export function toggleTerm(description: string, term: Term, on: boolean): string {
  let text = description
  const strip = (phrases: string[]) => {
    for (const phrase of [...phrases].sort((a, b) => b.length - a.length)) {
      const re = new RegExp(`(?:\\b(?:${[...STRONG, ...SOFT].map(escape).join("|")})\\s+)?\\b${escape(phrase)}\\b`, "gi")
      text = text.replace(re, "")
    }
  }
  if (on && term.exclusive) for (const other of TERMS) if (other.group === term.group && other.exclusive && other.id !== term.id) strip(other.phrases)
  if (!on) strip(term.phrases)
  text = tidy(text)
  if (on) text = text ? `${text}, ${term.label.toLowerCase()}` : term.label
  return text
}

/** The description with a library genre or tag added or taken out. */
export function toggleWord(description: string, word: string, on: boolean): string {
  if (on) {
    const text = tidy(description)
    return text ? `${text}, ${word.toLowerCase()}` : word.charAt(0).toUpperCase() + word.slice(1).toLowerCase()
  }
  return tidy(description.replace(new RegExp(`\\b${escape(word)}\\b`, "gi"), ""))
}

/** Commas and spaces left neat after words come out. */
function tidy(text: string): string {
  return text.replace(/\s+/g, " ").replace(/\s+,/g, ",").replace(/(,\s*)+,/g, ",").replace(/^[\s,]+|[\s,]+$/g, "")
    .replace(/\b(with|and)\s*$/i, "").replace(/[\s,]+$/g, "").trim()
}

const ENERGY_WORDS = ["Very chilled", "Chilled", "Easy", "Lively", "Driving"]
const MOOD_WORDS = ["wistful", "moody", "", "warm", "bright"]

/** A plain summary of what a config will play, for when nobody names it. */
export function describeConfig(config: VibeConfig): string {
  const parts: string[] = []
  const energy = config.feel?.energy
  if (energy !== undefined) parts.push(ENERGY_WORDS[Math.min(4, Math.floor(energy * 5))])
  const mood = config.feel?.mood
  if (mood !== undefined && MOOD_WORDS[Math.min(4, Math.floor(mood * 5))]) parts.push(MOOD_WORDS[Math.min(4, Math.floor(mood * 5))])
  const dance = config.feel?.danceability
  if (dance !== undefined && dance >= 0.65) parts.push("groovy")
  else if (dance !== undefined && dance <= 0.35) parts.push("floaty")
  const acoustic = config.feel?.acoustic
  if (acoustic !== undefined && acoustic >= 0.7) parts.push("acoustic")
  else if (acoustic !== undefined && acoustic <= 0.2) parts.push("electronic")
  const genres = (config.genres ?? []).map((g) => g.toLowerCase()).filter((g) => !parts.includes(g))
  const moods = (config.moods ?? []).map((m) => m.toLowerCase()).filter((m) => !parts.includes(m))
  if (genres.length) parts.push(genres.slice(0, 2).join(" and "))
  else if (moods.length) parts.push(moods[0])
  if (!parts.length) return ""
  const text = parts.join(" ")
  return text.charAt(0).toUpperCase() + text.slice(1)
}

/**
 * Tuning after the description changes: where the new words change a
 * setting that was also set by hand, the words win, so typing "lively"
 * after dragging Energy still does what it says.
 */
export function retune(tuning: Tuning, before: VibeConfig, after: VibeConfig): Tuning {
  const same = (a: unknown, b: unknown) => JSON.stringify(a ?? null) === JSON.stringify(b ?? null)
  const next: Tuning = { ...tuning }
  for (const k of Object.keys(next) as (keyof Tuning)[]) {
    if (k === "feel") continue
    if (!same(before[k], after[k])) delete next[k]
  }
  if (next.feel) {
    const feel = { ...next.feel }
    for (const f of Object.keys(feel) as Feel[]) if (!same(before.feel?.[f], after.feel?.[f])) delete feel[f]
    if (Object.keys(feel).length) next.feel = feel
    else delete next.feel
  }
  return next
}
