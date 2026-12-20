/** Search result filtering, as the legacy renderResults did it. Pure, so it is tested directly. */
import type { Folder, SearchResults, Track } from "@/lib/api/types"
import { serviceKey } from "./format"

export type SourceFilter = "all" | "tidal" | "ytmusic" | "soundcloud" | "spotify"
export type KindFilter = "all" | "Track" | "Album" | "Playlist" | "Artist"

export const SOURCE_FILTERS: { id: SourceFilter; label: string }[] = [
  { id: "all", label: "All sources" },
  { id: "tidal", label: "Tidal" },
  { id: "ytmusic", label: "YouTube Music" },
  { id: "soundcloud", label: "SoundCloud" },
  { id: "spotify", label: "Spotify" },
]

export const KIND_FILTERS: { id: KindFilter; label: string }[] = [
  { id: "all", label: "Everything" },
  { id: "Track", label: "Tracks" },
  { id: "Album", label: "Albums" },
  { id: "Playlist", label: "Playlists" },
  { id: "Artist", label: "Artists" },
]

const ORDER: Record<string, number> = { Album: 0, Playlist: 1, Artist: 2, Collection: 3 }

export const matchesSource = (filter: SourceFilter) => (item: { service: string }) =>
  filter === "all" || serviceKey(item.service) === filter

/** Show available sources even before they have returned any results. */
export function visibleSources(enabled: Set<string> | undefined): SourceFilter[] {
  return SOURCE_FILTERS.map((filter) => filter.id).filter((id) => id === "all" || enabled?.has(id))
}

export function filterResults(results: SearchResults, source: SourceFilter, kind: KindFilter): { tracks: Track[]; folders: Folder[] } {
  const tracks = kind === "all" || kind === "Track" ? results.tracks.filter(matchesSource(source)) : []
  const folders = kind === "Track" ? [] : results.folders
    .filter((f) => matchesSource(source)(f) && (kind === "all" || f.kind === kind))
    .sort((a, b) => (ORDER[a.kind] ?? 3) - (ORDER[b.kind] ?? 3))
  return { tracks, folders }
}

export const folderHeading = (kind: KindFilter): string =>
  ({ all: "Albums, playlists and artists", Album: "Albums", Playlist: "Playlists", Artist: "Artists", Track: "Collections" })[kind]
