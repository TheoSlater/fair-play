/**
 * A playlist or release in the library: its tracks, its genres (anyone
 * signed in can tag it), Request all, and a menu for sync, detach, rename
 * (its owner) and removal (anyone signed in).
 */
import { useState } from "react"
import { GenreInput } from "@/components/library/GenreInput"
import { GenreChips, TrackList, usePlayable } from "@/components/library/LibraryTrackRow"
import { nameOf, plural } from "@/components/library/model"
import { DetailHead, MoreMenu } from "@/components/library/parts"
import { useRemoval } from "@/components/library/removal"
import { Button } from "@/components/ui/button"
import { DropdownMenuItem, DropdownMenuSeparator } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Spinner } from "@/components/ui/spinner"
import { useLibraryActions, useLibraryEditor } from "@/hooks/use-library"
import type { OfficeLikesModel } from "@/hooks/use-office-likes"
import { useRequestTracks } from "@/hooks/use-request-tracks"
import { sourceName } from "@/lib/format"
import type { Library, LibraryCollection } from "@/lib/api/types"

export const kindLabel = (item: LibraryCollection) =>
  item.kind === "ep" ? "EP" : item.kind[0].toUpperCase() + item.kind.slice(1)

export function modeLabel(item: LibraryCollection): string {
  if (item.mode === "managed") return "Fair Play playlist"
  if (item.mode === "synced") return `Synced from ${sourceName(item.service)}`
  return kindLabel(item)
}

export function CollectionDetail({ collection, library, likes, onRemoved, onAlbum }: {
  collection: LibraryCollection
  library: Library
  likes: OfficeLikesModel
  onRemoved: () => void
  onAlbum: (key: string) => void
}) {
  const editor = useLibraryEditor()
  const actions = useLibraryActions()
  const removal = useRemoval()
  const { request, pending } = useRequestTracks()
  const playable = usePlayable()
  const [genres, setGenres] = useState<string[] | null>(null)
  const [title, setTitle] = useState<string | null>(null)
  const owner = !!editor && editor.id === collection.createdBy
  const byKey = new Map(library.tracks.map((item) => [item.key, item]))
  const tracks = collection.tracks.flatMap((key) => byKey.get(key) ?? [])
  const ready = tracks.filter(playable).map((item) => item.track)

  function saveGenres(next: string[]) {
    setGenres(next)
    void actions.update({ id: collection.id, genres: next }).finally(() => setGenres(null))
  }

  const heading = title !== null ? (
    <form className="flex flex-wrap gap-2" onSubmit={(event) => {
      event.preventDefault()
      void actions.update({ id: collection.id, title }).then((saved) => { if (saved) setTitle(null) })
    }}>
      <Input aria-label="Playlist name" value={title} maxLength={120} autoFocus onChange={(event) => setTitle(event.target.value)} className="min-w-40 flex-1" />
      <Button type="submit" size="sm" disabled={!title.trim() || actions.pending}>Save</Button>
      <Button type="button" variant="ghost" size="sm" onClick={() => setTitle(null)}>Cancel</Button>
    </form>
  ) : collection.title

  return (
    <div className="grid min-w-0 gap-8">
      <DetailHead art={collection.art} title={heading}
        meta={<>
          {collection.subtitle && <span>{collection.subtitle}</span>}
          <span>{modeLabel(collection)}</span>
          <span className="tabular-nums">{plural(tracks.length, "track")}</span>
          {collection.createdBy && <span>Added by {nameOf(library.people, collection.createdBy)}</span>}
        </>}>
        <Button size="lg" disabled={!ready.length || pending} onClick={() => void request(ready, collection.title)}>
          Request all{ready.length ? ` ${ready.length}` : ""}
        </Button>
        {actions.syncing && <Spinner />}
        {editor && (
          <MoreMenu label={`More for ${collection.title}`} className="size-10 bg-foreground/10 opacity-100! text-foreground">
            {owner && collection.mode === "synced" && (
              <>
                <DropdownMenuItem disabled={actions.syncing} onClick={() => void actions.sync(collection.id)}>Sync now</DropdownMenuItem>
                <DropdownMenuItem onClick={() => void actions.detach(collection.id)}>Detach</DropdownMenuItem>
              </>
            )}
            {owner && collection.mode === "managed" && <DropdownMenuItem onClick={() => setTitle(collection.title)}>Rename</DropdownMenuItem>}
            {owner && collection.mode !== "release" && <DropdownMenuSeparator />}
            <DropdownMenuItem variant="destructive" onClick={() => { removal.removeCollection(collection); onRemoved() }}>
              Remove from library
            </DropdownMenuItem>
          </MoreMenu>
        )}
      </DetailHead>

      {editor
        ? <GenreInput label={`Genres for ${collection.title}`} value={genres ?? collection.genres} onChange={saveGenres} />
        : <GenreChips genres={collection.genres} />}
      {collection.syncError && <p role="status" className="text-sm text-destructive">Last sync failed: {collection.syncError}</p>}

      {tracks.length
        ? <TrackList label={`Tracks in ${collection.title}`} items={tracks} library={library} likes={likes} within={collection} onAlbum={onAlbum} />
        : <p className="text-muted-foreground">No tracks yet.</p>}
    </div>
  )
}
