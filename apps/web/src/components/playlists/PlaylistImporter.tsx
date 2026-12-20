/** Preview a shared track or collection before sending an ordered batch to the queue. */
import { ArrowClockwiseIcon } from "@phosphor-icons/react"
import { m } from "motion/react"
import { useEffect, useEffectEvent, useMemo, useState } from "react"
import { ServiceIcon } from "@/components/brand/service-icon"
import { TrackThumb } from "@/components/queue/TrackThumb"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Spinner } from "@/components/ui/spinner"
import { TrackRow } from "@/components/discovery/TrackRow"
import { ImportToLibrary } from "@/components/library/AddToLibrary"
import { useResolvePlaylist } from "@/hooks/use-server"
import { useRequestTracks } from "@/hooks/use-request-tracks"
import { isApiError } from "@/lib/api/client"
import type { AvailablePlaylistTrack, PlaylistPreview, PlaylistTrack } from "@/lib/api/types"
import { useIdentity } from "@/providers/identity"

const ERROR_TITLES: Record<string, string> = {
  playlist_not_found: "That didn’t open",
  provider_unavailable: "Can’t import from there yet",
  unsupported_provider: "Can’t import from there",
  short_link: "Use the full link",
  not_playlist: "That link couldn’t be opened",
  source_disabled: "Can’t import from there yet",
  busy: "One moment",
}
const RETRYABLE = new Set(["busy", "volumio_unreachable", "volumio_error", "server_error"])

const isAvailable = (track: PlaylistTrack): track is AvailablePlaylistTrack => track.available && typeof track.uri === "string"

export function partialNote(data: PlaylistPreview): string {
  const missing = data.total !== null && data.total > data.loaded ? data.total - data.loaded : 0
  const of = data.total ? ` of ${data.total}` : ""
  switch (data.partialReason) {
    case "limit": return `This ${data.kind} is too long to load in full. Showing the first ${data.loaded} tracks${of}.`
    case "loop":
    case "page_failed": return `${data.providerName} stopped part way through. Showing the first ${data.loaded} tracks${of}; the rest didn’t load.`
    case "missing": return `${data.providerName} lists ${data.total} tracks but returned ${data.loaded}. The other ${missing} aren’t available to play.`
    default: return ""
  }
}

export function PlaylistImporter({ link, previewSignal }: { link: string; previewSignal: number }) {
  const resolve = useResolvePlaylist()
  const { withName } = useIdentity()
  const preview = useEffectEvent(() => withName(() => resolve.mutate(link)))
  useEffect(() => { preview() }, [link, previewSignal])

  return (
    <div className="min-h-0 flex-1 overflow-y-auto overscroll-contain px-4 pb-16 sm:px-8" aria-live="polite">
      {resolve.isPending ? (
        <p className="flex items-center gap-3 py-12 text-muted-foreground"><Spinner />Opening it through the player…</p>
      ) : resolve.isError ? (
        <ImportError error={resolve.error} onRetry={() => withName(() => resolve.mutate(link))} />
      ) : resolve.data ? (
        <PlaylistPreviewView key={`${resolve.data.uri}|${resolve.submittedAt}`} data={resolve.data} link={link} />
      ) : null}
    </div>
  )
}

function ImportError({ error, onRetry }: { error: Error; onRetry: () => void }) {
  const api = isApiError(error) ? error : null
  const detail = api?.kind === "timeout" ? "The player took too long to open that link. Try again in a moment."
    : api?.kind === "network" ? "Fair Play can’t be reached right now. Check your connection." : error.message
  const retry = !api || api.kind !== "http" || RETRYABLE.has(api.code)
  const title = (api && ERROR_TITLES[api.code]) || (api?.kind === "http" ? "Check the link" : "That didn’t come back")
  return (
    <div className="flex max-w-xl flex-col items-start gap-3 py-12">
      <p className="font-heading text-3xl leading-tight text-destructive">{title}</p>
      <p className="text-muted-foreground">{detail}</p>
      {retry && <Button variant="glass" onClick={onRetry}><ArrowClockwiseIcon data-icon="inline-start" />Try again</Button>}
    </div>
  )
}

function PlaylistPreviewView({ data, link }: { data: PlaylistPreview; link: string }) {
  const { request, pending } = useRequestTracks()
  const playable = useMemo(() => data.tracks.filter(isAvailable), [data.tracks])
  const [added, setAdded] = useState<ReadonlySet<number>>(new Set())
  // Select every playable track initially. The button shows the exact count.
  const [selected, setSelected] = useState<ReadonlySet<number>>(() => new Set(playable.map((t) => t.position)))

  const open = playable.filter((t) => !added.has(t.position))
  const chosen = open.filter((t) => selected.has(t.position))
  const target = open.length
  const unavailable = data.loaded - data.available

  const selectFirst = (on: boolean) => setSelected(new Set(on ? open.map((t) => t.position) : []))
  const toggle = (position: number, on: boolean) => setSelected((previous) => {
    const next = new Set(previous)
    if (on) next.add(position)
    else next.delete(position)
    return next
  })
  const add = async () => {
    if (!chosen.length || pending) return
    const batch = chosen.map(({ position: _position, available: _available, ...track }) => track)
    if (await request(batch, data.title)) {
      setAdded((previous) => new Set([...previous, ...chosen.map((t) => t.position)]))
      setSelected(new Set())
    }
  }

  const notes = [partialNote(data), unavailable ? `${unavailable} ${unavailable === 1 ? "track can’t" : "tracks can’t"} be played on this player and ${unavailable === 1 ? "is" : "are"} shown greyed out.` : ""].filter(Boolean)

  return (
    <m.section initial={{ opacity: 0, y: 6 }} animate={{ opacity: 1, y: 0 }} transition={{ duration: 0.25 }} aria-labelledby="playlist-title" className="max-w-3xl pt-2">
      <header className="mb-4 grid grid-cols-[auto_minmax(0,1fr)] items-end gap-4 sm:gap-6">
        <TrackThumb title={data.title || data.label} art={data.art} size="xl" className="rounded-lg" />
        <div className="min-w-0">
          <p className="flex items-center gap-2 text-sm text-muted-foreground"><ServiceIcon service={data.service} />{data.title ? data.label : data.providerName}</p>
          <h3 id="playlist-title" className="mt-1 line-clamp-2 pb-[0.14em] font-heading text-2xl leading-tight break-words sm:text-3xl">{data.title || (data.kind === "mix" ? data.label : data.label)}</h3>
          <p className="mt-1 text-sm text-foreground/80 tabular-nums">
            {!data.loaded ? "No tracks" : data.loaded === 1 ? "1 track" : `${data.loaded} tracks`}{data.complete || !data.loaded ? "" : " loaded"}
          </p>
          {data.importable > 0 && <div className="mt-3"><ImportToLibrary body={{ url: link, genres: [], mode: "synced" }} /></div>}
        </div>
      </header>
      {notes.map((note) => (
        <p key={note} className={data.complete ? "mb-2 max-w-2xl text-sm text-muted-foreground" : "mb-2 max-w-2xl text-sm text-warning"}>{note}</p>
      ))}
      {playable.length > 0 && (
        <div className="sticky top-0 z-10 -mx-2 mb-2 flex flex-wrap items-center gap-3 rounded-2xl bg-popover/85 p-2 backdrop-blur-xl">
          <label className="flex items-center gap-2 text-sm">
            <Checkbox
              checked={target > 0 && chosen.length === target}
              indeterminate={chosen.length > 0 && chosen.length < target}
              disabled={target === 0}
              onCheckedChange={selectFirst}
            />
            Select all
          </label>
          <Button className="ml-auto" disabled={pending || chosen.length === 0} onClick={() => void add()}>
            {chosen.length ? `Add ${chosen.length === 1 ? "1 track" : `${chosen.length} tracks`}` : "Add selected"}
          </Button>
        </div>
      )}
      {data.tracks.length > 0 && (
        <ol>
          {data.tracks.map((track) => isAvailable(track) ? (
            <TrackRow
              key={track.position}
              track={track}
              showSource={false}
              className={added.has(track.position) ? "opacity-70" : undefined}
              leading={
                <Checkbox
                  aria-label={`Select ${track.title}, track ${track.position}`}
                  checked={selected.has(track.position)}
                  disabled={added.has(track.position)}
                  onCheckedChange={(on) => toggle(track.position, on)}
                />
              }
              trailing={added.has(track.position) ? <span className="text-sm text-foreground/80">Added</span> : <span />}
            />
          ) : (
            <li key={track.position} className="grid grid-cols-[1.5rem_3rem_minmax(0,1fr)_auto] items-center gap-3 py-1.5 text-muted-foreground/70">
              <Checkbox disabled aria-label={`${track.title || "Track"} is unavailable`} />
              <span aria-hidden="true" className="grid size-12 place-items-center rounded-md bg-secondary font-heading">{track.position}</span>
              <div className="min-w-0">
                <p className="truncate">{track.title || "Unknown track"}</p>
                <p className="truncate text-sm">{track.reason}</p>
              </div>
              <span className="text-sm">Unavailable</span>
            </li>
          ))}
        </ol>
      )}
    </m.section>
  )
}
