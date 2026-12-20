/** Per-browser preferences, saved like the browser identity. Unknown or invalid values fall back to defaults. */
import { isRecord } from "@/lib/api/parse"
import { isMusicApp, type MusicApp } from "@/lib/music-links"

export type Placement = "end" | "start"
export type MotionPreference = "system" | "reduce"

export interface Settings {
  /** Where your new requests go in your own line. Other people's turns never move. */
  placement: Placement
  /** Tint the interface with the playing cover's colours. */
  artworkColours: boolean
  /** Follow the system's reduced-motion setting, or always reduce. */
  motion: MotionPreference
  /** Your music app: titles, artists and albums open there; "" copies them instead. */
  musicApp: MusicApp
  /** Developer tools in Settings: tap the Settings title seven times, or open with ?dev=1. */
  developer: boolean
}

export const SETTINGS_KEY = "fair-play-settings"
export const DEFAULT_SETTINGS: Settings = { placement: "end", artworkColours: true, motion: "system", musicApp: "", developer: false }

export function parseSettings(value: unknown): Settings {
  const data = isRecord(value) ? value : {}
  return {
    placement: data.placement === "start" ? "start" : "end",
    artworkColours: data.artworkColours !== false,
    motion: data.motion === "reduce" ? "reduce" : "system",
    musicApp: isMusicApp(data.musicApp) ? data.musicApp : "",
    developer: data.developer === true,
  }
}

export function loadSettings(): Settings {
  let settings = DEFAULT_SETTINGS
  try {
    settings = parseSettings(JSON.parse(localStorage.getItem(SETTINGS_KEY) || "null"))
  } catch {
    // Defaults.
  }
  return developerFromAddress(settings)
}

/** ?dev=1 (or 0) switches developer mode for this browser, then leaves the address as it was. */
function developerFromAddress(settings: Settings): Settings {
  if (typeof window === "undefined") return settings
  const params = new URLSearchParams(window.location.search)
  const dev = params.get("dev")
  if (dev !== "1" && dev !== "0") return settings
  params.delete("dev")
  const query = params.toString()
  window.history.replaceState(window.history.state, "", `${window.location.pathname}${query ? `?${query}` : ""}${window.location.hash}`)
  const next = { ...settings, developer: dev === "1" }
  saveSettings(next)
  return next
}

export function saveSettings(settings: Settings): void {
  try {
    localStorage.setItem(SETTINGS_KEY, JSON.stringify(settings))
  } catch {
    // Kept for this visit only.
  }
}
