/**
 * Search from the queue: a full-width field, and track results from every
 * source in place of the queue while there's a term.
 */
import { MagnifyingGlassIcon, XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { forwardRef } from "react"
import { ServiceIcon } from "@/components/brand/service-icon"
import { ExplicitMark } from "@/components/ui/explicit-mark"
import { RequestButton } from "@/components/ui/request-button"
import { Spinner } from "@/components/ui/spinner"
import { useSearchQuery } from "@/hooks/use-server"
import { OffSources } from "@/components/brand/OffSources"
import { filterResults } from "@/lib/filter"
import { clock } from "@/lib/format"
import { TrackThumb } from "./TrackThumb"

export const SEARCH_MIN = 3

export const QueueSearchField = forwardRef<HTMLInputElement, { value: string; onChange: (value: string) => void; className?: string }>(
  function QueueSearchField({ value, onChange, className }, ref) {
    return (
      <label className={cn("relative block min-w-0 flex-1", className)}>
        <MagnifyingGlassIcon aria-hidden="true" className="pointer-events-none absolute top-1/2 left-3.5 size-4 -translate-y-1/2 text-muted-foreground" />
        <input
          ref={ref}
          type="search"
          value={value}
          maxLength={200}
          autoComplete="off"
          enterKeyHint="search"
          aria-label="Search music"
          placeholder="Search music"
          onChange={(event) => onChange(event.target.value)}
          onKeyDown={(event) => {
            // Escape clears the term first; a second Escape closes the sheet.
            if (event.key === "Escape" && value) { event.stopPropagation(); event.preventDefault(); onChange("") }
          }}
          className="h-10.5 w-full rounded-full bg-foreground/9 pr-10 pl-10 text-[0.9375rem] text-foreground outline-none transition-[background-color,box-shadow] duration-150 placeholder:text-muted-foreground hover:bg-foreground/12 focus-visible:bg-foreground/13 focus-visible:ring-2 focus-visible:ring-primary/60 [&::-webkit-search-cancel-button]:appearance-none"
        />
        {value && (
          <button
            type="button"
            aria-label="Clear search"
            onClick={(event) => { onChange(""); (event.currentTarget.previousElementSibling as HTMLInputElement | null)?.focus() }}
            className="absolute top-1/2 right-1.5 grid size-7.5 -translate-y-1/2 place-items-center rounded-full text-muted-foreground outline-none transition-colors duration-150 hover:bg-foreground/10 hover:text-foreground focus-visible:ring-2 focus-visible:ring-ring/60"
          >
            <XIcon className="size-3.5" weight="bold" aria-hidden="true" />
          </button>
        )}
      </label>
    )
  },
)

export function QueueSearchResults({ term }: { term: string }) {
  const query = useSearchQuery(term, "all", term.length >= SEARCH_MIN)
  const status = (text: React.ReactNode) => <p role="status" className="flex items-center gap-2.5 px-3 py-6 text-sm text-muted-foreground">{text}</p>
  if (term.length < SEARCH_MIN) return status("Keep typing…")
  if (query.isPending) return status(<><Spinner />Searching every source…</>)
  if (query.isError) return status(query.error.message)
  const { tracks } = filterResults(query.data, "all", "all")
  return (
    <>
      <div className="flex items-baseline gap-2 px-3 pt-6 pb-1.5">
        <h2 className="text-[0.9375rem] font-semibold">Results</h2>
        <span className="text-sm text-muted-foreground tabular-nums">{tracks.length || "None"}</span>
      </div>
      <div className="overflow-x-auto px-2 pb-1.5 [scrollbar-width:none]"><OffSources /></div>
      {tracks.length > 0 && (
        <ul className="grid gap-0.5" aria-label="Results">
          {tracks.slice(0, 30).map((track) => (
            <li key={`${track.service}:${track.uri}`} className="grid grid-cols-[2.75rem_minmax(0,1fr)_auto_2.25rem] items-center gap-x-3 rounded-2xl px-2.5 py-2 transition-colors duration-150 hover:bg-foreground/7">
              <TrackThumb title={track.title} art={track.art} className="size-11 rounded-[10px]" />
              <div className="min-w-0">
                <p className="flex min-w-0 items-center gap-1.5 text-sm font-medium"><span className="truncate">{track.title}</span>{track.explicit && <ExplicitMark />}</p>
                <p className="flex min-w-0 items-center gap-1.5 text-[0.8125rem] text-muted-foreground">
                  <ServiceIcon service={track.service} className="size-3.5 shrink-0" />
                  <span className="truncate">{track.artist || track.album || track.source}</span>
                </p>
              </div>
              <span className="text-[0.8125rem] text-muted-foreground tabular-nums">{clock(track.duration)}</span>
              <RequestButton tracks={[track]} label={track.title} icon="plus" unavailable={track.unavailable} />
            </li>
          ))}
        </ul>
      )}
    </>
  )
}
