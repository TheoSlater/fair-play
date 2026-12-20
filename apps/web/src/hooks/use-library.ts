/**
 * The office library: tracks people added, collections (playlists and
 * releases) and the shared genre vocabulary. Votes are joined in the view.
 */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { useEffect, useMemo } from "react"
import { toast } from "sonner"
import { LIBRARY_KEY, VOTES_KEY, useLiveConnected } from "@/hooks/use-live-state"
import { api, type LibraryImportBody } from "@/lib/api/endpoints"
import type { Genre, Library, LibraryImport, Track } from "@/lib/api/types"
import { useIdentity } from "@/providers/identity"

export { LIBRARY_KEY } from "@/hooks/use-live-state"
const GENRES_KEY = ["genres"] as const

const libraryQuery = { queryKey: LIBRARY_KEY, queryFn: ({ signal }: { signal?: AbortSignal }) => api.library(signal) }
const genresQuery = { queryKey: GENRES_KEY, queryFn: ({ signal }: { signal?: AbortSignal }) => api.genres(signal), staleTime: 60_000 }

export function useLibrary(enabled = true) {
  const live = useLiveConnected()
  const catalogue = useQuery({
    ...libraryQuery,
    enabled,
    staleTime: live ? Infinity : 10_000,
    refetchInterval: live ? false : 10000,
  })
  const votes = useQuery({
    queryKey: VOTES_KEY, queryFn: ({ signal }) => api.votes(signal), enabled,
    staleTime: live ? Infinity : 10_000, refetchInterval: live ? false : 10000,
  })
  const data = useMemo(() => {
    const library = catalogue.data
    if (!library || !votes.data) return library
    const summary = votes.data
    return { ...library, people: { ...library.people, ...summary.people }, tracks: library.tracks.map((track) => {
      const vote = summary.votes[track.key]
      return vote ? { ...track, count: vote.people.length, likedBy: vote.people, recent: vote.recent } : track
    }) }
  }, [catalogue.data, votes.data])
  return { ...catalogue, data }

}

export function useGenres(enabled = true) {
  return useQuery({ ...genresQuery, enabled })
}

/**
 * Loads the library (and the genre vocabulary) once the app is idle, so the
 * panel opens on data already in the cache and only refreshes behind it.
 */
export function usePrefetchLibrary() {
  const client = useQueryClient()
  useEffect(() => {
    const load = () => {
      void client.prefetchQuery({ ...libraryQuery, staleTime: 10_000 })
      void client.prefetchQuery(genresQuery)
    }
    if ("requestIdleCallback" in window) {
      const id = window.requestIdleCallback(load, { timeout: 3000 })
      return () => window.cancelIdleCallback(id)
    }
    const timer = setTimeout(load, 1500)
    return () => clearTimeout(timer)
  }, [client])
}

/** Whoever can change the library: signed in with Google, not a guest. */
export function useLibraryEditor() {
  const { identity } = useIdentity()
  return identity && !identity.guest ? identity : null
}

const message = (error: unknown, fallback: string) => error instanceof Error ? error.message : fallback

/**
 * A library mutation. With `patch`, the cached library changes straight away
 * and goes back if the server says no; either way it is refetched after.
 */
function useAction<A, R>(run: (args: A) => Promise<R>, failure: string, patch?: (library: Library, args: A) => Library) {
  const client = useQueryClient()
  const live = useLiveConnected()
  return useMutation({
    mutationFn: run,
    onMutate: async (args: A) => {
      if (!patch) return undefined
      await client.cancelQueries({ queryKey: LIBRARY_KEY })
      const before = client.getQueryData<Library>(LIBRARY_KEY)
      const optimistic = before && client.setQueryData<Library>(LIBRARY_KEY, patch(before, args))
      return { before, optimistic }
    },
    onError: (error, _args, context) => {
      if (context?.before && client.getQueryData(LIBRARY_KEY) === context.optimistic) client.setQueryData(LIBRARY_KEY, context.before)
      toast(message(error, failure))
    },
    onSettled: () => !live ? client.invalidateQueries({ queryKey: LIBRARY_KEY }) : undefined,
  })
}

const asList = (keys: string | string[]) => (typeof keys === "string" ? [keys] : keys)

function withoutTracks(library: Library, { key, collection }: { key: string | string[]; collection?: string }): Library {
  const keys = new Set(asList(key))
  if (collection) return { ...library, collections: library.collections.map((item) => item.id === collection ? { ...item, tracks: item.tracks.filter((k) => !keys.has(k)) } : item) }
  return { ...library, tracks: library.tracks.filter((item) => !keys.has(item.key)) }
}

/** One mutation per library action, each toasting its own failure and refreshing the library. */
export function useLibraryActions() {

  const importTo = useAction((body: LibraryImportBody) => api.importToLibrary(body), "Couldn’t import that.")
  const add = useAction(({ track, collection }: { track: Track; collection?: string }) => api.addToLibrary(track, collection), "Couldn’t add that track.")
  const remove = useAction(({ key, collection }: { key: string | string[]; collection?: string }) => api.removeFromLibrary(key, collection), "Couldn’t remove that.", withoutTracks)
  const restore = useAction((keys: string[]) => api.restoreToLibrary(keys), "Couldn’t put that back.")
  const trackGenres = useAction(({ key, genres }: { key: string; genres: string[] }) => api.setTrackGenres(key, genres), "Couldn’t save those genres.",
    (library, { key, genres }) => ({ ...library, tracks: library.tracks.map((item) => item.key === key ? { ...item, genres } : item) }))
  const create = useAction(({ title, genres }: { title: string; genres: string[] }) => api.createCollection(title, genres), "Couldn’t create that playlist.")
  const update = useAction(({ id, ...changes }: { id: string; title?: string; genres?: string[] }) => api.updateCollection(id, changes), "Couldn’t save that playlist.",
    (library, { id, ...changes }) => ({ ...library, collections: library.collections.map((item) => item.id === id ? { ...item, ...changes } : item) }))
  const removeCollection = useAction((id: string) => api.removeCollection(id), "Couldn’t remove that.",
    (library, id) => ({ ...library, collections: library.collections.filter((item) => item.id !== id) }))
  const detach = useAction((id: string) => api.detachCollection(id), "Couldn’t detach that playlist.")
  const sync = useAction((id: string) => api.syncCollection(id), "Couldn’t sync that playlist.")

  /** Resolves to the result, or null after a failure (already toasted). */
  const attempt = <A, R>(mutation: { mutateAsync: (args: A) => Promise<R> }) => async (args: A): Promise<R | null> => {
    try { return await mutation.mutateAsync(args) } catch { return null }
  }

  return {
    importTo: attempt<LibraryImportBody, LibraryImport>(importTo),
    add: attempt(add),
    remove: attempt(remove),
    restore: attempt(restore),
    setTrackGenres: attempt(trackGenres),
    create: attempt(create),
    update: attempt(update),
    removeCollection: attempt(removeCollection),
    detach: attempt(detach),
    sync: attempt(sync),
    pending: [importTo, add, remove, restore, trackGenres, create, update, removeCollection, detach, sync].some((m) => m.isPending),
    importing: importTo.isPending,
    syncing: sync.isPending,
  }
}

/**
 * Suggestions for what someone is typing: names starting with the text
 * first, then names containing it, each by how often the office uses them.
 */
export function suggestGenres(genres: readonly Genre[], query: string, exclude: readonly string[], limit = 8): string[] {
  const term = query.trim().toLocaleLowerCase()
  const taken = new Set(exclude.map((name) => name.toLocaleLowerCase()))
  const starts: Genre[] = []
  const contains: Genre[] = []
  for (const genre of genres) {
    const name = genre.name.toLocaleLowerCase()
    if (taken.has(name)) continue
    if (!term || name.startsWith(term)) starts.push(genre)
    else if (name.includes(term) || name.split(/[\s&/-]+/).some((word) => word.startsWith(term))) contains.push(genre)
  }
  const rank = (a: Genre, b: Genre) => b.uses - a.uses || a.name.localeCompare(b.name)
  return [...starts.sort(rank), ...contains.sort(rank)].slice(0, limit).map((genre) => genre.name)
}
