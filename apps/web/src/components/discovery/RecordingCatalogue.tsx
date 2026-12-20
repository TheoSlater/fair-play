import { ArrowClockwiseIcon, CaretDownIcon, PlusIcon } from "@phosphor-icons/react"
import { m } from "motion/react"
import { useMemo, useState } from "react"
import { Button } from "@/components/ui/button"
import { Spinner } from "@/components/ui/spinner"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { ServiceIcon } from "@/components/brand/service-icon"
import { TrackThumb } from "@/components/queue/TrackThumb"
import { useRecordingsQuery } from "@/hooks/use-server"
import { useCatalogue } from "@/hooks/use-providers"
import { useRequestTracks } from "@/hooks/use-request-tracks"
import type { Recording } from "@/lib/api/types"
import { clock } from "@/lib/format"

export function recordingMatches(recording: Recording, term: string): boolean {
  return [recording.title, recording.recordedAt, recording.note, recording.kind, ...recording.tags].join(" ").toLocaleLowerCase().includes(term.toLocaleLowerCase())
}
const date = (value: string) => new Date(value.replace(" ", "T")).toLocaleDateString(undefined, { year: "numeric", month: "short", day: "numeric", timeZone: "UTC" })

/** The configured catalogue's recordings. Renders nothing without one. */
export function RecordingCatalogue({ term = "", compact = false, onBrowse }: { term?: string; compact?: boolean; onBrowse?: () => void }) {
  const catalogue = useCatalogue()
  const query = useRecordingsQuery(!!catalogue)
  const [kind, setKind] = useState("all")
  const [limit, setLimit] = useState(12)
  const kinds = useMemo(() => [...new Set(query.data?.recordings.map((recording) => recording.kind).filter(Boolean))], [query.data])
  const filtered = query.data?.recordings.filter((recording) => recordingMatches(recording, term) && (kind === "all" || recording.kind === kind)) ?? []
  if (!catalogue) return null
  return (
    <section aria-label={`${catalogue.name} recordings`} className="mt-6 max-w-4xl pb-6">
      <div className="mb-4 flex flex-wrap items-center justify-between gap-3">
        <h3 className="flex items-center gap-2 font-heading text-2xl"><ServiceIcon service={catalogue.id} />{catalogue.name}</h3>
        {compact ? <Button variant="glass" size="sm" onClick={onBrowse}>Browse recordings</Button> : kinds.length > 1 && (
          <ToggleGroup aria-label="Recording type" value={[kind]} onValueChange={(value) => { if (value[0]) { setKind(value[0]); setLimit(12) } }}>
            <ToggleGroupItem value="all" variant="filter" size="sm">All recordings</ToggleGroupItem>
            {kinds.map((value) => <ToggleGroupItem key={value} value={value} variant="filter" size="sm">{value}s</ToggleGroupItem>)}
          </ToggleGroup>
        )}
      </div>
      {query.isPending && <p role="status" className="flex items-center gap-2 py-8 text-muted-foreground"><Spinner />Loading recordings…</p>}
      {query.isError && <div className="space-y-3 py-6"><p role="status">{query.error.message}</p><Button variant="glass" onClick={() => void query.refetch()}><ArrowClockwiseIcon />Refresh recordings</Button></div>}
      {query.data?.issue && <p role="status" className="mb-4 text-sm text-warning">{query.data.issue}</p>}
      {query.data && !filtered.length && <p className="py-8 text-muted-foreground">{term ? `No ${catalogue.name} recordings match “${term}”.` : "No published recordings are available yet."}</p>}
      <ul>{filtered.slice(0, compact ? 5 : limit).map((recording) => <RecordingRow key={recording.id} recording={recording} source={catalogue.name} longSeconds={query.data?.longRecordingSeconds ?? catalogue.longSeconds ?? 900} />)}</ul>
      {!compact && filtered.length > limit && <Button className="mt-4" variant="glass" onClick={() => setLimit((n) => n + 12)}>Show more recordings</Button>}
      {Boolean(query.data?.rejected) && <p className="mt-3 text-sm text-muted-foreground">Some records have invalid metadata and cannot be listed.</p>}
    </section>
  )
}

function RecordingRow({ recording, source, longSeconds }: { recording: Recording; source: string; longSeconds: number }) {
  const [expanded, setExpanded] = useState(false)
  const { request, pending } = useRequestTracks()
  const long = recording.duration >= longSeconds
  return (
    <li className="border-b border-foreground/6 py-3">
      <div className="flex items-center gap-3">
        <TrackThumb title={recording.title} art={recording.art} />
        <button className="min-w-0 flex-1 rounded-md text-left outline-none focus-visible:ring-2 focus-visible:ring-ring" aria-expanded={expanded} aria-label={`Details for ${recording.title}`} onClick={() => setExpanded((value) => !value)}>
          <span className="flex items-center gap-2"><span className="truncate font-medium">{recording.title}</span><CaretDownIcon className="size-3 shrink-0" /></span>
          <span className="mt-1 flex flex-wrap gap-x-2 text-xs text-muted-foreground">{recording.kind && <span>{recording.kind}</span>}<span>{date(recording.recordedAt)}</span><span>{clock(recording.duration)}</span><span>{recording.format}</span>{long && <span className="text-warning">Long recording</span>}</span>
        </button>
        <Button variant="glass" size="icon-lg" aria-label={`Queue ${recording.title}`} disabled={pending || !recording.available} onClick={() => void request([recording])}><PlusIcon /></Button>
      </div>
      {!recording.available && <p className="mt-2 text-sm text-muted-foreground">{recording.reason}</p>}
      {expanded && <m.div initial={{ opacity: 0 }} animate={{ opacity: 1 }} className="mt-3 space-y-2 wrap-break-word rounded-xl bg-foreground/4 p-4 text-sm">
        <p className="font-medium">{recording.title}</p>
        <p className="text-muted-foreground">{recording.kind && `${recording.kind} · `}{date(recording.recordedAt)} · {clock(recording.duration)} · {recording.format || "Unavailable format"}</p>
        {recording.note && <p className="whitespace-pre-wrap">{recording.note}</p>}
        {recording.tags.length > 0 && <p className="text-muted-foreground">{recording.tags.join(" · ")}</p>}
        <p className="text-xs text-muted-foreground">{source}{long ? " · This recording may take a substantially longer queue turn." : ""}</p>
      </m.div>}
    </li>
  )
}
