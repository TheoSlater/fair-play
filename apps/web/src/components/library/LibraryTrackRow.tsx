/**
 * Library tracks as rows: artwork, title and artist, album, genres, the
 * heart, a Request that shows on hover, and a menu for playlists, genres and
 * removal. Genres open in place under the row.
 */
import { AnimatePresence, m, useReducedMotion } from "motion/react"
import { InfoIcon } from "@phosphor-icons/react"
import { useState } from "react"
import { ServiceIcon } from "@/components/brand/service-icon"
import { GenreInput } from "@/components/library/GenreInput"
import { albumKey } from "@/components/library/model"
import { Art, leaving, MoreMenu } from "@/components/library/parts"
import { useHidden, useRemoval } from "@/components/library/removal"
import { LikeButton } from "@/components/likes/LikeButton"
import { Button } from "@/components/ui/button"
import {
  DropdownMenuItem, DropdownMenuSeparator, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger,
} from "@/components/ui/dropdown-menu"
import { useLibraryActions, useLibraryEditor } from "@/hooks/use-library"
import type { OfficeLikesModel } from "@/hooks/use-office-likes"
import { RequestButton } from "@/components/ui/request-button"
import { useSources } from "@/hooks/use-server"
import type { Library, LibraryCollection, LibraryTrack } from "@/lib/api/types"
import { sourceName } from "@/lib/format"
import { cn } from "@/lib/utils"

export { nameOf, names } from "@/components/library/model"

/** Whether the jukebox can play a track's source right now. */
export function usePlayable() {
  const sources = useSources()
  return (item: LibraryTrack) => {
    const source = item.track.service === "spop" ? "spotify" : item.track.service
    // A matched version on a source that is on plays in its place.
    return sources ? sources.has(source) || item.versions.some((version) => sources.has(version)) : item.available
  }
}

export function GenreChips({ genres }: { genres: string[] }) {
  if (!genres.length) return null
  return (
    <ul className="genre-chip-scroll flex min-w-0 gap-1.5 overflow-x-auto" tabIndex={0} aria-label="Genres">
      {genres.map((genre) => (
        <li key={genre} className="shrink-0 rounded-full bg-foreground/10 px-2 py-0.5 text-xs whitespace-nowrap text-muted-foreground">{genre}</li>
      ))}
    </ul>
  )
}

/** Where a track can play: its own source, then each source it has been matched on. Sources that are off are dimmed. */
export function TrackSources({ item }: { item: LibraryTrack }) {
  const sources = useSources()
  const own = item.track.service === "spop" ? "spotify" : item.track.service
  const all = [own, ...item.versions.filter((source) => source !== own)]
  return (
    <span role="img" aria-label={`On ${all.map(sourceName).join(", ")}`} className="flex shrink-0 items-center gap-1">
      {all.map((source) => (
        <ServiceIcon key={source} service={source} className={cn("size-3", sources && !sources.has(source) && "opacity-40")} />
      ))}
    </span>
  )
}

/** Shared by every row in a list, so each row stays cheap. */
interface ListContext {
  library: Library
  likes: OfficeLikesModel
  /** The playlist being shown, so a track can be taken out of it. */
  within?: LibraryCollection
  onAlbum?: (key: string) => void
}

const PAGE = 100

export function TrackList({ items, label, ...context }: ListContext & { items: LibraryTrack[]; label: string }) {
  const hidden = useHidden()
  const still = useReducedMotion()
  const [shown, setShown] = useState(PAGE)
  const visible = items.filter((item) => !hidden.has(item.key))
  return (
    <>
      <ul aria-label={label} className="-mx-2.5 grid">
        <AnimatePresence initial={false}>
          {visible.slice(0, shown).map((item) => (
            <m.li key={item.key} exit={still ? { opacity: 0 } : leaving} className="min-w-0">
              <LibraryTrackRow item={item} {...context} />
            </m.li>
          ))}
        </AnimatePresence>
      </ul>
      {visible.length > shown && (
        <Button variant="player" className="mt-3" onClick={() => setShown((n) => n + PAGE)}>Show more</Button>
      )}
    </>
  )
}

export function LibraryTrackRow({ item, library, likes, within, onAlbum }: ListContext & { item: LibraryTrack }) {
  const editor = !!useLibraryEditor()
  const actions = useLibraryActions()
  const removal = useRemoval()
  const playable = usePlayable()(item)
  const [draft, setDraft] = useState<string[] | null>(null)
  const title = item.track.title
  const playlists = library.collections.filter((playlist) => playlist.mode === "managed" && playlist.id !== within?.id && !playlist.tracks.includes(item.key))
  const album = item.track.album.trim()
  const fromPlaylist = editor && within?.mode === "managed"
  const menu = editor || (album && onAlbum)

  return (
    <div className="group/item grid min-w-0 grid-cols-[2.75rem_minmax(0,1fr)_auto_2rem] items-center gap-x-3.5 rounded-xl px-2.5 py-2 transition-colors duration-150 hover:bg-foreground/6 md:grid-cols-[2.75rem_minmax(0,2fr)_minmax(0,1.2fr)_minmax(0,1fr)_3rem_auto_2rem]">
      <Art src={item.track.art} title={title} className="size-11 rounded-lg text-lg" />
      <div className="min-w-0">
        <p className="truncate font-medium" title={title}>{title}</p>
        <div className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground">
          <p className="truncate">{item.track.artist}</p>
          <TrackSources item={item} />
        </div>
      </div>
      <p className="hidden truncate text-sm text-muted-foreground md:block">{album}</p>
      <div className="hidden min-w-0 items-center gap-1 md:flex">
        <GenreChips genres={item.genres} />
        {item.discogsUrl && <a href={item.discogsUrl} target="_blank" rel="noopener noreferrer" className="shrink-0 rounded-sm text-muted-foreground" aria-label="Data provided by Discogs" title="Data provided by Discogs">
          <InfoIcon size={14} aria-hidden="true" />
        </a>}
      </div>
      <div className="hidden md:block">
        <LikeButton item={{ ...item, count: likes.countFor(item.key, item.count) }} liked={likes.isLiked(item.key)}
          busy={!likes.canVote}
          onClick={() => likes.toggle({ key: item.key, title })} />
      </div>
      <RequestButton tracks={[item.track]} label={title} unavailable={!playable}
        className="focus-visible:opacity-100 data-[phase=added]:opacity-100 data-[phase=sending]:opacity-100 [@media(hover:hover)]:opacity-0 [@media(hover:hover)]:group-hover/item:opacity-100" />
      {menu ? (
        <MoreMenu label={`More for ${title}`}>
          {album && onAlbum && <DropdownMenuItem onClick={() => onAlbum(albumKey(item))}>Go to album</DropdownMenuItem>}
          {editor && playlists.length > 0 && (
            <DropdownMenuSub>
              <DropdownMenuSubTrigger>Add to playlist</DropdownMenuSubTrigger>
              <DropdownMenuSubContent className="max-h-72">
                {playlists.map((playlist) => (
                  <DropdownMenuItem key={playlist.id} onClick={() => void actions.add({ track: item.track, collection: playlist.id })}>
                    <span className="truncate">{playlist.title}</span>
                  </DropdownMenuItem>
                ))}
              </DropdownMenuSubContent>
            </DropdownMenuSub>
          )}
          {editor && <DropdownMenuItem onClick={() => setDraft(item.genres)}>Edit genres</DropdownMenuItem>}
          {editor && <DropdownMenuSeparator />}
          {fromPlaylist && within && (
            <DropdownMenuItem variant="destructive" onClick={() => removal.removeFromPlaylist(item, within)}>Remove from playlist</DropdownMenuItem>
          )}
          {editor && (
            <DropdownMenuItem variant="destructive" onClick={() => void removal.removeTracks([item.key], title)}>Remove from library</DropdownMenuItem>
          )}
        </MoreMenu>
      ) : <span />}
      {draft && (
        <form className="col-span-full grid gap-2 pt-3 pb-1 md:col-start-2" onSubmit={(event) => {
          event.preventDefault()
          void actions.setTrackGenres({ key: item.key, genres: draft }).then((saved) => { if (saved) setDraft(null) })
        }}>
          <GenreInput label={`Genres for ${title}`} value={draft} onChange={setDraft} autoFocus />
          <div className="flex gap-2">
            <Button type="submit" size="sm" disabled={actions.pending}>Save</Button>
            <Button type="button" variant="ghost" size="sm" onClick={() => setDraft(null)}>Cancel</Button>
          </div>
        </form>
      )}
    </div>
  )
}
