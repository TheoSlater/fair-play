/**
 * Links that open a track, artist or album in someone's own music app. A
 * track already on that service links straight to it (its Volumio address
 * names the service's own id); anything else opens a search there.
 *
 * The links are the services' web addresses, which open the app where it is
 * installed (phones, Apple Music on a Mac) and the web player otherwise.
 */

export type MusicApp = "" | "spotify" | "apple" | "tidal" | "ytmusic" | "soundcloud"

export const MUSIC_APPS: { value: MusicApp; label: string }[] = [
  { value: "", label: "Copy instead" },
  { value: "spotify", label: "Spotify" },
  { value: "apple", label: "Apple Music" },
  { value: "tidal", label: "Tidal" },
  { value: "ytmusic", label: "YouTube Music" },
  { value: "soundcloud", label: "SoundCloud" },
]

export const isMusicApp = (value: unknown): value is MusicApp => MUSIC_APPS.some((app) => app.value === value)

export type LinkKind = "title" | "artist" | "album"

export interface Linkable {
  uri: string
  service: string
  title: string
  artist: string
  album: string
}

const enc = encodeURIComponent

/**
 * The first artist of "A, B feat. C", which searches better than all of them.
 * "&" stays: it is as often part of one act's name (Chase & Status) as a join.
 */
export function leadArtist(artist: string): string {
  return artist.split(/\s*(?:,|;|\s\/\s|\bfeat\.?\s|\bft\.?\s)\s*/i)[0]?.trim() || artist.trim()
}

/** The service's own link to a track on it, or null when the address doesn't say. */
function trackLink(app: MusicApp, track: Linkable): string | null {
  const service = track.service === "spop" ? "spotify" : track.service
  if (service !== app) return null
  if (app === "spotify") {
    const id = /^spotify:track:([A-Za-z0-9]+)$/.exec(track.uri)?.[1]
    return id ? `https://open.spotify.com/track/${id}` : null
  }
  if (app === "tidal") {
    const id = /^tidal:\/\/(?:song|track)\/(\d+)/.exec(track.uri)?.[1]
    return id ? `https://tidal.com/browse/track/${id}` : null
  }
  if (app === "ytmusic") {
    // ytmusic/song@explodeTrackData:o=<url-encoded JSON with the video id>
    let raw = track.uri
    try { raw = decodeURIComponent(track.uri) } catch { /* use as is */ }
    const id = /"videoId":"([\w-]{6,})"/.exec(raw)?.[1]
    return id ? `https://music.youtube.com/watch?v=${id}` : null
  }
  return null
}

function search(app: MusicApp, kind: LinkKind, query: string): string | null {
  const q = enc(query)
  switch (app) {
    case "spotify": return `https://open.spotify.com/search/${q}${kind === "artist" ? "/artists" : kind === "album" ? "/albums" : "/tracks"}`
    case "apple": return `https://music.apple.com/search?term=${q}`
    case "tidal": return `https://tidal.com/search?q=${q}`
    case "ytmusic": return `https://music.youtube.com/search?q=${q}`
    case "soundcloud": return `https://soundcloud.com/search${kind === "artist" ? "/people" : kind === "album" ? "/albums" : "/sounds"}?q=${q}`
    default: return null
  }
}

/** Where clicking a track's title, artist or album goes in app, or null to copy instead. */
export function musicLink(app: MusicApp, kind: LinkKind, track: Linkable): string | null {
  if (!app) return null
  const artist = leadArtist(track.artist)
  if (kind === "title") {
    if (!track.title) return null
    return trackLink(app, track) ?? search(app, kind, [track.title, artist].filter(Boolean).join(" "))
  }
  if (kind === "artist") return artist ? search(app, kind, artist) : null
  return track.album ? search(app, kind, [track.album, artist].filter(Boolean).join(" ")) : null
}
