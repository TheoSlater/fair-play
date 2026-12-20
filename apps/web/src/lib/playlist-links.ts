/** Recognise which service a pasted playlist link belongs to (display only; the server validates). */
const IMPORT_HOSTS: Record<string, string> = {
  "tidal.com": "tidal", "www.tidal.com": "tidal", "listen.tidal.com": "tidal", "embed.tidal.com": "tidal",
  "music.youtube.com": "ytmusic", "youtube.com": "ytmusic", "www.youtube.com": "ytmusic", "m.youtube.com": "ytmusic",
  "open.spotify.com": "spotify", "play.spotify.com": "spotify",
}

export const IMPORT_NAMES: Record<string, string> = { tidal: "Tidal", ytmusic: "YouTube Music", spotify: "Spotify" }

export function recognise(text: string): string | null {
  const value = text.trim()
  if (!value) return null
  if (/^spotify:/i.test(value)) return "spotify"
  try {
    const url = new URL(/^[a-z]+:\/\//i.test(value) ? value : `https://${value}`)
    return IMPORT_HOSTS[url.hostname.toLowerCase()] ?? null
  } catch {
    return null
  }
}

/** Something that reads as a link rather than a search term. */
export const looksLikeLink = (text: string): boolean => /^(https?:\/\/|spotify:)|^[\w-]+(\.[\w-]+)+\//i.test(text.trim())
