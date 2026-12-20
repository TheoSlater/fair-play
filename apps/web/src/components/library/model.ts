/**
 * What the library panel shows, derived from the library: albums grouped from
 * tracks, genres by size, who took part, and the views you can move between.
 */
import type { Folder, Genre, Library, LibraryCollection, LibraryTrack, Person } from "@/lib/api/types"

export type LibraryView =
  | { name: "home" }
  | { name: "tracks" }
  | { name: "albums" }
  | { name: "playlists" }
  | { name: "genre"; genre: string }
  | { name: "person"; id: string }
  | { name: "collection"; id: string }
  | { name: "album"; key: string }
  | { name: "folder"; folder: Folder }
  | { name: "import" }
  | { name: "new" }
  | { name: "catalogue" }

/** An album made of library tracks that share an album title and lead artist. */
export interface LibraryAlbum {
  key: string
  title: string
  artist: string
  art: string
  tracks: LibraryTrack[]
  addedAt: number
}

export const nameOf = (people: Record<string, Person>, id: string) => people[id]?.name || "Someone"

export function names(people: Record<string, Person>, ids: string[], shown = 2): string {
  const list = ids.slice(0, shown).map((id) => nameOf(people, id))
  const more = ids.length - list.length
  if (more > 0) return `${list.join(", ")} and ${more} more`
  return list.length > 1 ? `${list.slice(0, -1).join(", ")} and ${list.at(-1)}` : list.join("")
}

const lead = (artist: string) => artist.split(/,| & | feat\.? | ft\.? /i)[0].trim()

export const albumKey = (item: LibraryTrack) =>
  `${lead(item.track.artist).toLocaleLowerCase()}|${item.track.album.trim().toLocaleLowerCase()}`

export function albumsOf(tracks: LibraryTrack[]): LibraryAlbum[] {
  const albums = new Map<string, LibraryAlbum>()
  for (const item of tracks) {
    const title = item.track.album.trim()
    if (!title) continue
    const artist = lead(item.track.artist)
    const key = albumKey(item)
    const album = albums.get(key)
    if (album) {
      album.tracks.push(item)
      album.addedAt = Math.max(album.addedAt, item.addedAt)
      if (!album.art) album.art = item.track.art
    } else {
      albums.set(key, { key, title, artist, art: item.track.art, tracks: [item], addedAt: item.addedAt })
    }
  }
  return [...albums.values()]
}

export interface GenreCount { name: string; count: number }

export function genreParents(vocabulary: Genre[]) {
  return new Map(vocabulary.map(({ name, parent }) => [name, parent]))
}

export function trackGenres(genres: string[], parents?: ReadonlyMap<string, string>): Set<string> {
  const names = new Set<string>()
  for (const genre of genres) {
    let name: string | undefined = genre
    while (name && !names.has(name)) {
      names.add(name)
      name = parents?.get(name)
    }
  }
  return names
}

/** Count each track once per genre, including ancestors. */
export function genresOf(tracks: LibraryTrack[], parents?: ReadonlyMap<string, string>): GenreCount[] {
  const genres = new Map<string, GenreCount>()
  for (const item of tracks) {
    for (const name of trackGenres(item.genres, parents)) {
      const genre = genres.get(name) ?? { name, count: 0 }
      genre.count++
      genres.set(name, genre)
    }
  }
  return [...genres.values()].sort((a, b) => b.count - a.count || a.name.localeCompare(b.name))
}

/** Everyone who added, liked or brought in something, by name. */
export function peopleOf(library: Library): string[] {
  return [...new Set([
    ...library.tracks.flatMap((item) => [item.addedBy, ...item.likedBy]),
    ...library.collections.map((item) => item.createdBy),
  ])].filter((id) => id && library.people[id]).sort((a, b) => nameOf(library.people, a).localeCompare(nameOf(library.people, b)))
}

export const matches = (term: string, ...fields: string[]) => {
  const needle = term.trim().toLocaleLowerCase()
  return !needle || fields.some((field) => field.toLocaleLowerCase().includes(needle))
}

export const trackMatches = (item: LibraryTrack, term: string) =>
  matches(term, item.track.title, item.track.artist, item.track.album, ...item.genres)

export const collectionMatches = (item: LibraryCollection, term: string) =>
  matches(term, item.title, item.subtitle, ...item.genres)

export const plural = (count: number, one: string, many = `${one}s`) => `${count} ${count === 1 ? one : many}`
