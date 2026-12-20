/**
 * Music from the sources, inside the library: search results as rows and
 * covers, and an album, playlist or artist opened as its own page. Anything
 * can be requested, and people signed in can add it to the library.
 */
import { ArrowClockwiseIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { useState } from "react"
import { toast } from "sonner"
import { ServiceIcon } from "@/components/brand/service-icon"
import { ImportToLibrary } from "@/components/library/AddToLibrary"
import { plural } from "@/components/library/model"
import { Art, Covers, DetailHead, MoreMenu, Section, type CoverItem } from "@/components/library/parts"
import { Button } from "@/components/ui/button"
import {
  DropdownMenuItem, DropdownMenuSub, DropdownMenuSubContent, DropdownMenuSubTrigger,
} from "@/components/ui/dropdown-menu"
import { RequestButton } from "@/components/ui/request-button"
import { Spinner } from "@/components/ui/spinner"
import { useLibrary, useLibraryActions, useLibraryEditor } from "@/hooks/use-library"
import { useRequestTracks } from "@/hooks/use-request-tracks"
import { useBrowseQuery, useCatalogueSources, usePrefetchBrowse, useQueueQuery, useSearchQuery, useSources } from "@/hooks/use-server"
import type { ApiError } from "@/lib/api/client"
import type { Folder, Track } from "@/lib/api/types"
import { clock } from "@/lib/format"
import { filterResults, SOURCE_FILTERS, visibleSources, type SourceFilter } from "@/lib/filter"

export function SourcePills({ source, onSource }: { source: SourceFilter; onSource: (source: SourceFilter) => void }) {
  const sources: SourceFilter[] = visibleSources(useCatalogueSources())
  const playable = useSources()
  const off = (useQueueQuery().data?.accounts ?? []).some((account) => !account.enabled)
  if (sources.length < 3 && !off) return null
  return (
    <div role="radiogroup" aria-label="Source" className="-mx-1 flex gap-1.5 overflow-x-auto px-1 py-1 [scrollbar-width:none]">
      {SOURCE_FILTERS.filter((filter) => sources.includes(filter.id)).map((filter) => (
        <button key={filter.id} type="button" role="radio" aria-checked={source === filter.id} onClick={() => onSource(filter.id)}
          className="flex h-8 shrink-0 items-center gap-1.5 rounded-full px-3.5 text-sm text-muted-foreground outline-none transition-colors duration-150 hover:bg-foreground/8 hover:text-foreground focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-checked:bg-foreground/12 aria-checked:text-foreground">
          {filter.id !== "all" && <ServiceIcon service={filter.id} className={cn("size-3.5", !playable?.has(filter.id) && "opacity-50")} />}
          {filter.id === "all" || playable?.has(filter.id) ? filter.label : <><span className="line-through decoration-1">{filter.label}</span><span className="sr-only">, off</span></>}
        </button>
      ))}
    </div>
  )
}

function AddMenuItems({ track }: { track: Track }) {
  const actions = useLibraryActions()
  const library = useLibrary()
  const playlists = library.data?.collections.filter((item) => item.mode === "managed") ?? []
  const add = (collection?: { id: string; title: string }) =>
    void actions.add({ track, collection: collection?.id }).then((done) => {
      if (done !== null) toast(collection ? `Added to ${collection.title}` : "Added to the library")
    })
  return (
    <>
      <DropdownMenuItem onClick={() => add()}>Add to library</DropdownMenuItem>
      {playlists.length > 0 && (
        <DropdownMenuSub>
          <DropdownMenuSubTrigger>Add to playlist</DropdownMenuSubTrigger>
          <DropdownMenuSubContent className="max-h-72">
            {playlists.map((playlist) => (
              <DropdownMenuItem key={playlist.id} onClick={() => add(playlist)}><span className="truncate">{playlist.title}</span></DropdownMenuItem>
            ))}
          </DropdownMenuSubContent>
        </DropdownMenuSub>
      )}
    </>
  )
}

export function CatalogueTrackRow({ track }: { track: Track }) {
  const editor = !!useLibraryEditor()
  return (
    <li className="group/item grid min-w-0 grid-cols-[2.75rem_minmax(0,1fr)_auto_auto_2rem] items-center gap-x-3.5 rounded-xl px-2.5 py-2 transition-colors duration-150 hover:bg-foreground/6">
      <Art src={track.art} title={track.title} className="size-11 rounded-lg text-lg" />
      <div className="min-w-0">
        <p className="truncate font-medium">{track.title}</p>
        <p className="flex min-w-0 items-center gap-2 text-sm text-muted-foreground">
          <span className="truncate">{track.artist || track.album || "Unknown artist"}</span>
          <ServiceIcon service={track.service} className="size-3.5 shrink-0" />
        </p>
      </div>
      <span className="hidden text-sm text-muted-foreground tabular-nums sm:block">{clock(track.duration)}</span>
      <RequestButton tracks={[track]} label={track.title} unavailable={track.unavailable} />
      {editor ? <MoreMenu label={`More for ${track.title}`}><AddMenuItems track={track} /></MoreMenu> : <span />}
    </li>
  )
}

function folderCover(folder: Folder, open: (folder: Folder) => void, prefetch: (uri: string) => void): CoverItem {
  return {
    id: `${folder.service}:${folder.uri}`,
    title: folder.title,
    art: folder.art,
    subtitle: <><ServiceIcon service={folder.service} className="size-3.5 shrink-0" /><span className="truncate">{folder.artist || folder.kind}</span></>,
    onOpen: () => open(folder),
    prefetch: () => prefetch(folder.uri),
  }
}

function Failure({ error, onRetry }: { error: ApiError; onRetry: () => void }) {
  const detail = error.kind === "timeout" ? "The sources took too long to answer."
    : error.kind === "network" ? "Fair Play can’t be reached right now." : error.message
  return (
    <div className="flex flex-wrap items-center gap-3">
      <p role="status" className="text-muted-foreground">{detail}</p>
      <Button variant="player" size="sm" onClick={onRetry}><ArrowClockwiseIcon data-icon="inline-start" />Try again</Button>
    </div>
  )
}

/** How many results the sources have for a term, once they've answered (shares the results' query). */
export function useSourceCount(term: string, source: SourceFilter): number | null {
  const query = useSearchQuery(term, source, term.length >= 3)
  if (term.length < 3 || !query.data) return null
  const { tracks, folders } = filterResults(query.data, source, "all")
  return tracks.length + folders.length
}

/** Search results from the sources for a term of three or more characters. */
export function CatalogueResults({ term, source, onFolder }: { term: string; source: SourceFilter; onFolder: (folder: Folder) => void }) {
  const query = useSearchQuery(term, source, term.length >= 3)
  const prefetch = usePrefetchBrowse()
  const [shown, setShown] = useState(10)
  if (term.length < 3) return null
  if (query.isPending) return <p role="status" className="flex items-center gap-3 text-muted-foreground"><Spinner />Searching every source…</p>
  if (query.isError) return <Failure error={query.error} onRetry={() => void query.refetch()} />
  const { tracks, folders } = filterResults(query.data, source, "all")
  if (!tracks.length && !folders.length) return <p role="status" className="text-muted-foreground">No matches from the sources.</p>
  const shelf = (kind: Folder["kind"], title: string) => {
    const items = folders.filter((folder) => folder.kind === kind)
    return items.length > 0 && (
      <Section title={title} count={items.length}>
        <Covers shelf label={title} items={items.map((folder) => ({ ...folderCover(folder, onFolder, prefetch), round: kind === "Artist" }))} />
      </Section>
    )
  }
  // Artists first: searching a name is usually looking for them.
  return (
    <>
      {shelf("Artist", "Artists")}
      {tracks.length > 0 && (
        <Section title="Tracks" count={tracks.length}>
          <ul aria-label="Tracks from the sources" className={cn("-mx-2.5 grid", query.isFetching && "opacity-60")}>
            {tracks.slice(0, shown).map((track) => <CatalogueTrackRow key={`${track.service}:${track.uri}`} track={track} />)}
          </ul>
          {tracks.length > shown && <Button variant="player" className="mt-3" onClick={() => setShown((n) => n + 15)}>Show more</Button>}
        </Section>
      )}
      {shelf("Album", "Albums")}
      {shelf("Playlist", "Playlists")}
    </>
  )
}

/** An album, playlist or artist from a source, opened. */
export function FolderView({ folder, onFolder }: { folder: Folder; onFolder: (folder: Folder) => void }) {
  const query = useBrowseQuery(folder.uri, true)
  const prefetch = usePrefetchBrowse()
  const { request, pending } = useRequestTracks()
  const tracks = query.data?.tracks ?? []
  const playable = tracks.filter((track) => !track.unavailable)
  const folders = query.data?.folders ?? []
  const importable = folder.kind === "Album" || folder.kind === "Playlist"
  return (
    <div className="grid min-w-0 gap-9">
      <DetailHead art={folder.art} title={folder.title}
        meta={<>
          {folder.artist && <span>{folder.artist}</span>}
          <span className="flex items-center gap-1.5"><ServiceIcon service={folder.service} className="size-3.5" />{folder.source}</span>
          {query.data && <span className="tabular-nums">{plural(tracks.length, "track")}</span>}
        </>}>
        <Button size="lg" disabled={!playable.length || pending} onClick={() => void request(playable, folder.title)}>
          Request all{playable.length ? ` ${playable.length}` : ""}
        </Button>
        {importable && (
          <ImportToLibrary variant="glass" body={{ uri: folder.uri, service: folder.service, kind: folder.kind.toLowerCase(),
            title: folder.title, artist: folder.artist, genres: [], mode: "synced" }} />
        )}
      </DetailHead>
      {query.isPending ? <p role="status" className="flex items-center gap-3 text-muted-foreground"><Spinner />Finding the tracks…</p>
        : query.isError ? <Failure error={query.error} onRetry={() => void query.refetch()} />
        : (
          <>
            {tracks.length > 0 && (
              <ul aria-label={`Tracks in ${folder.title}`} className="-mx-2.5 grid">
                {tracks.map((track, index) => <CatalogueTrackRow key={`${track.uri}-${index}`} track={track} />)}
              </ul>
            )}
            {folders.length > 0 && (
              <Section title="More">
                <Covers label={`More from ${folder.title}`} items={folders.map((child) => folderCover(child, onFolder, prefetch))} />
              </Section>
            )}
            {!tracks.length && !folders.length && <p role="status" className="text-muted-foreground">This source returned no tracks.</p>}
          </>
        )}
    </div>
  )
}
