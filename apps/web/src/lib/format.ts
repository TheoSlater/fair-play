/** Small display helpers shared by the player, queue and discovery. */
import { catalogueName } from "./services"

export const clock = (seconds: number): string => {
  const s = Number(seconds)
  return Number.isFinite(s) && s > 0 ? `${Math.floor(s / 60)}:${String(Math.floor(s % 60)).padStart(2, "0")}` : ""
}

const SOURCES: Record<string, string> = {
  tidal: "Tidal", tidalconnect: "Tidal Connect", spotify: "Spotify", spop: "Spotify", ytmusic: "YouTube Music",
  soundcloud: "SoundCloud", mpd: "Volumio", webradio: "Web radio", airplay_emulation: "AirPlay", upnp: "UPnP",
}
export const sourceName = (service: string): string => catalogueName(service) || SOURCES[service] || service || "Volumio"

/** The filter id a result belongs to (Spotify has two Volumio service names). */
export const serviceKey = (service: string): string => (service === "spop" ? "spotify" : service)

export const plural = (count: number, one: string, many = one + "s"): string => `${count} ${count === 1 ? one : many}`

/** Long titles (remixes, features) step down a size so the controls stay in view. */
export const titleLength = (title: string): "very-long" | "long" | undefined =>
  title.length >= 75 ? "very-long" : title.length >= 42 ? "long" : undefined
