/**
 * This instance's public settings (GET /api/instance and the live "settings"
 * field): its name, its word for the room, its clock and language, and what
 * is switched on. Keys mirror apps/server/internal/settings/instance.go.
 *
 * React reads them with useInstance(); formatters outside React (Track Record's
 * copy) read the latest with currentInstance(), which InstanceSync keeps up to date.
 */
import { isRecord } from "@/lib/api/parse"
import { DEFAULT_POLICY, parsePlaybackPolicy, type PlaybackPolicy } from "@/lib/playback-policy"

export interface Instance {
  /** Increases with every change an admin makes; a live update older than the cached one is ignored. */
  revision: number
  name: string
  description: string
  /** Lowercase noun for where the music plays: "office", "studio". */
  room: string
  /** IANA zone, or "" for the server's own (the browser's is used to show times). */
  timezone: string
  /** BCP 47 tag for dates and times. */
  locale: string
  guests: boolean
  publicRead: boolean
  vibes: boolean
  record: boolean
  /** Queue and playback policy (lib/playback-policy.ts). */
  playback: PlaybackPolicy
}

export const DEFAULT_INSTANCE: Instance = {
  revision: 0, name: "Fair Play", description: "", room: "room", timezone: "", locale: "en",
  guests: true, publicRead: true, vibes: true, record: true, playback: DEFAULT_POLICY,
}

const text = (value: unknown, fallback: string) => (typeof value === "string" ? value : fallback)
const flag = (value: unknown, fallback: boolean) => (typeof value === "boolean" ? value : fallback)

/** Unknown or missing values fall back to the defaults, so an older server still works. */
export function parseInstance(value: unknown): Instance {
  const data = isRecord(value) ? value : {}
  const values = isRecord(data.values) ? data.values : {}
  const d = DEFAULT_INSTANCE
  return {
    revision: typeof data.revision === "number" ? data.revision : 0,
    name: text(values["instance.name"], d.name) || d.name,
    description: text(values["instance.description"], d.description),
    room: text(values["terms.room"], d.room) || d.room,
    timezone: text(values["instance.timezone"], d.timezone),
    locale: text(values["instance.locale"], d.locale) || d.locale,
    guests: flag(values["access.guests"], d.guests),
    publicRead: flag(values["access.publicRead"], d.publicRead),
    vibes: flag(values["features.vibes"], d.vibes),
    record: flag(values["features.record"], d.record),
    playback: parsePlaybackPolicy(values),
  }
}

/** The words the interface uses for this instance's room. */
export interface Terms {
  /** "office" */
  room: string
  /** "Office" */
  Room: string
  /** "Office Likes" */
  likes: string
  /** "Office Mix", the vibe that plays the whole library */
  mix: string
}

const title = (words: string) => words.replace(/(^|\s)(\p{L})/gu, (_, space: string, letter: string) => space + letter.toUpperCase())

export function termsFor(room: string): Terms {
  const Room = title(room)
  return { room, Room, likes: `${Room} Likes`, mix: `${Room} Mix` }
}

let current = DEFAULT_INSTANCE

/** The latest instance settings, for code outside React. */
export const currentInstance = () => current
export const currentTerms = () => termsFor(current.room)

export function setCurrentInstance(instance: Instance) {
  current = instance
}

/** Formatting options on the instance's clock and language. */
export function clockOptions(): { locale: string; timeZone: string | undefined } {
  return { locale: current.locale, timeZone: current.timezone || undefined }
}
