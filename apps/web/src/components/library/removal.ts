/**
 * Removing things from the library, with a few seconds to undo. Tracks leave
 * the cached library at once and are hidden on the server; undo puts them
 * straight back in the cache and restores them exactly. A
 * playlist or release is hidden here first and only removed once the undo
 * has passed, since removing one can't be taken back.
 */
import { useQueryClient } from "@tanstack/react-query"
import { useSyncExternalStore } from "react"
import { toast } from "sonner"
import { LIBRARY_KEY, useLibraryActions } from "@/hooks/use-library"
import type { Library, LibraryCollection, LibraryTrack } from "@/lib/api/types"

const UNDO_MS = 6000

let hidden: ReadonlySet<string> = new Set()
const listeners = new Set<() => void>()
const setHidden = (change: (next: Set<string>) => void) => {
  const next = new Set(hidden)
  change(next)
  hidden = next
  listeners.forEach((listener) => listener())
}
const subscribe = (listener: () => void) => {
  listeners.add(listener)
  return () => { listeners.delete(listener) }
}

/** Collections on their way out: views leave them out while the undo lasts. */
export function useHidden(): ReadonlySet<string> {
  return useSyncExternalStore(subscribe, () => hidden, () => hidden)
}

export function useRemoval() {
  const actions = useLibraryActions()
  const client = useQueryClient()

  /** Hide tracks from the library; `label` names them in the toast. */
  const removeTracks = async (keys: string[], label: string) => {
    if (!keys.length) return
    const wanted = new Set(keys)
    const items = client.getQueryData<Library>(LIBRARY_KEY)?.tracks.filter((item) => wanted.has(item.key)) ?? []
    const done = await actions.remove({ key: keys.length === 1 ? keys[0] : keys })
    if (done === null) return
    toast(`Removed ${label}`, {
      duration: UNDO_MS,
      action: {
        label: "Undo",
        onClick: () => {
          client.setQueryData<Library>(LIBRARY_KEY, (library) => library && {
            ...library, tracks: [...library.tracks.filter((item) => !wanted.has(item.key)), ...items],
          })
          void actions.restore(keys)
        },
      },
    })
  }

  const removeCollection = (collection: LibraryCollection) => {
    let undone = false
    setHidden((next) => next.add(collection.id))
    toast(`Removed ${collection.title}`, {
      duration: UNDO_MS,
      action: {
        label: "Undo",
        onClick: () => {
          undone = true
          setHidden((next) => next.delete(collection.id))
        },
      },
    })
    window.setTimeout(() => {
      if (undone) return
      void actions.removeCollection(collection.id).finally(() => setHidden((next) => next.delete(collection.id)))
    }, UNDO_MS)
  }

  /** Take a track out of one Fair Play playlist (it stays in the library). */
  const removeFromPlaylist = (item: LibraryTrack, playlist: LibraryCollection) =>
    void actions.remove({ key: item.key, collection: playlist.id }).then((done) => {
      if (done !== null) toast(`Removed from ${playlist.title}`, {
        duration: UNDO_MS,
        action: { label: "Undo", onClick: () => void actions.add({ track: item.track, collection: playlist.id }) },
      })
    })

  return { removeTracks, removeCollection, removeFromPlaylist }
}
