/**
 * The instance's playback and queue policy: public settings the server
 * enforces (apps/server/internal/settings/playback.go). The web app only
 * reflects them, so controls are disabled before the server would refuse.
 */
import type { Identity, Role } from "@/lib/api/types"

export type ResetMode = "daily" | "scheduled" | "manual"
export type Duplicates = "allow" | "person" | "queue"
export type SkipPolicy = "anyone" | "own"

export interface PlaybackPolicy {
  reset: ResetMode
  /** HH:MM on the instance clock. */
  resetTime: string
  /** mon…sun, comma-separated: the days a scheduled reset runs. */
  resetDays: string
  turnSize: number
  /** Waiting requests per person; 0 is no limit. */
  perPerson: number
  /** Tracks per request; 0 is no limit. */
  batch: number
  duplicates: Duplicates
  explicit: boolean
  guestRequests: boolean
  guestPlayback: boolean
  skip: SkipPolicy
  maxVolume: number
  autoplay: boolean
  /** A vibe name, "mix" for the room's mix, or "" for none. */
  defaultVibe: string
}

/** Setting keys, for the admin client. */
export const PLAYBACK_KEYS = {
  reset: "queue.reset",
  resetTime: "queue.resetTime",
  resetDays: "queue.resetDays",
  turnSize: "queue.turnSize",
  perPerson: "queue.perPerson",
  batch: "queue.batch",
  duplicates: "queue.duplicates",
  explicit: "queue.explicit",
  guestRequests: "access.guestRequests",
  guestPlayback: "access.guestPlayback",
  skip: "playback.skip",
  maxVolume: "playback.maxVolume",
  autoplay: "playback.autoplay",
  defaultVibe: "vibes.default",
} as const satisfies Record<keyof PlaybackPolicy, string>

export type PlaybackKey = (typeof PLAYBACK_KEYS)[keyof PlaybackPolicy]

/** Today's behaviour: what an older server, or an unset instance, does. */
export const DEFAULT_POLICY: PlaybackPolicy = {
  reset: "daily", resetTime: "00:00", resetDays: "mon,tue,wed,thu,fri,sat,sun", turnSize: 1,
  perPerson: 0, batch: 0, duplicates: "allow", explicit: true, guestRequests: true, guestPlayback: true,
  skip: "anyone", maxVolume: 100, autoplay: true, defaultVibe: "",
}

const oneOf = <T extends string>(value: unknown, options: readonly T[], fallback: T): T =>
  typeof value === "string" && (options as readonly string[]).includes(value) ? (value as T) : fallback
const count = (value: unknown, fallback: number) => (typeof value === "number" && Number.isInteger(value) && value >= 0 ? value : fallback)
const flag = (value: unknown, fallback: boolean) => (typeof value === "boolean" ? value : fallback)
const text = (value: unknown, fallback: string) => (typeof value === "string" ? value : fallback)

/** Reads the policy from the public settings' values. */
export function parsePlaybackPolicy(values: Record<string, unknown>): PlaybackPolicy {
  const d = DEFAULT_POLICY
  const k = PLAYBACK_KEYS
  return {
    reset: oneOf(values[k.reset], ["daily", "scheduled", "manual"], d.reset),
    resetTime: text(values[k.resetTime], d.resetTime),
    resetDays: text(values[k.resetDays], d.resetDays),
    turnSize: Math.max(1, count(values[k.turnSize], d.turnSize)),
    perPerson: count(values[k.perPerson], d.perPerson),
    batch: count(values[k.batch], d.batch),
    duplicates: oneOf(values[k.duplicates], ["allow", "person", "queue"], d.duplicates),
    explicit: flag(values[k.explicit], d.explicit),
    guestRequests: flag(values[k.guestRequests], d.guestRequests),
    guestPlayback: flag(values[k.guestPlayback], d.guestPlayback),
    skip: oneOf(values[k.skip], ["anyone", "own"], d.skip),
    maxVolume: Math.min(100, Math.max(1, count(values[k.maxVolume], d.maxVolume))),
    autoplay: flag(values[k.autoplay], d.autoplay),
    defaultVibe: text(values[k.defaultVibe], d.defaultVibe),
  }
}

/** What someone may do with the queue and the player under the policy. */
export interface PlaybackRights {
  request: boolean
  control: boolean
  /** Skip any track; without it, only your own request. */
  skipAny: boolean
  volume: boolean
}

/**
 * Rights for a role, mirroring Server.Grants. Someone who hasn't joined is
 * treated as the guest they would become. Uses the role, not the permissions
 * /api/me sent, so a policy change shows at once without fetching /api/me.
 */
export function rightsFor(identity: Identity | null, policy: PlaybackPolicy): PlaybackRights {
  const role: Role = identity?.role ?? (identity && !identity.guest ? "member" : "guest")
  const guest = role === "guest"
  const playback = !guest || policy.guestPlayback
  return {
    request: !guest || policy.guestRequests,
    control: playback,
    skipAny: playback && (policy.skip === "anyone" || role === "admin"),
    volume: playback,
  }
}

/** Why tracks can't be requested now, or "" when they can. */
export function requestBlock(tracks: readonly { explicit?: boolean }[], policy: PlaybackPolicy, rights: PlaybackRights, waiting: number): string {
  if (!rights.request) return "Requests are off for guests"
  const allowed = policy.explicit ? tracks.length : tracks.filter((t) => !t.explicit).length
  if (tracks.length > 0 && allowed === 0) return "Explicit tracks are off"
  if (policy.batch > 0 && allowed > policy.batch) return `Up to ${policy.batch} at a time`
  if (policy.perPerson > 0 && waiting + allowed > policy.perPerson) {
    return waiting >= policy.perPerson ? `${policy.perPerson} waiting is the most` : `${policy.perPerson - waiting} more allowed`
  }
  return ""
}
