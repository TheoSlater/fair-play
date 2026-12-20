import { MusicNoteIcon, RepeatIcon, TagIcon } from "@phosphor-icons/react"
import { useState } from "react"
import { Button } from "@/components/ui/button"
import { LogSeverity, ServerLogs } from "./ServerLogs"
import { Input } from "@/components/ui/input"
import type { parseDiagnostics } from "@/lib/api/parse"

const time = new Intl.DateTimeFormat(undefined, { dateStyle: "short", timeStyle: "short" })
const formatTime = (seconds: number) => time.format(seconds * 1000)

const LOG_NAMES: Record<string, string> = {
  enrichment: "Genre lookup returned an error",
  "library sync": "Playlist sync failed",
  genres: "Genre catalogue could not be loaded",
  "play log": "Playback history could not be saved",
  volumio: "Volumio request failed",
  "publish queue": "Queue update could not be sent",
  "unexpected error": "Unexpected server error",
  provider_error_journal_unavailable: "Provider error journal unavailable",
}

function levelName(level: number) {
  if (level >= 8) return "Error"
  if (level >= 4) return "Warning"
  return "Info"
}

type Diagnostics = ReturnType<typeof parseDiagnostics>

/** Outstanding failures: genre lookups, playlist syncs and playback. */
export function ProblemsSection({ data }: { data: Diagnostics }) {
  const [showAllFailures, setShowAllFailures] = useState(false)
  return (
    <section aria-label="Outstanding failures" className="grid gap-2">
      {data.failures.length ? (
        <>
          <ul className="grid min-w-0 gap-2">
            {data.failures.slice(0, showAllFailures ? undefined : 8).map((entry, index) => {
              const Icon = entry.kind === "tagging" ? TagIcon : entry.kind === "playlist sync" ? RepeatIcon : MusicNoteIcon
              const warning = entry.kind === "tagging" && entry.status !== "failed"
              return (
                <li key={entry.id ? `${entry.kind}-${entry.id}` : index} className="flex min-w-0 items-start gap-3 rounded-2xl bg-foreground/5 p-3">
                  <span className={`rounded-lg p-2 ${warning ? "bg-amber-500/12 text-amber-200" : "bg-red-500/12 text-red-300"}`}>
                    <Icon size={18} aria-hidden="true" />
                  </span>
                  <div className="grid min-w-0 flex-1 gap-1">
                    <div className="flex flex-wrap items-center gap-x-2 gap-y-1">
                      <span className="min-w-0 break-words text-sm font-medium">{entry.title || "Untitled"}</span>
                      <span className="text-xs capitalize text-muted-foreground">{entry.kind}</span>
                      <LogSeverity level={warning ? 4 : 8} />
                    </div>
                    {entry.artist && <p className="break-words text-xs text-muted-foreground">{entry.artist}</p>}
                    <p className="break-words text-sm text-muted-foreground">{entry.reason || "No reason was recorded for this failure."}</p>
                    {(entry.at > 0 || entry.retryAt > 0) && <p className="text-xs text-muted-foreground">
                      {entry.at > 0 && `Failed ${formatTime(entry.at)}`}
                      {entry.at > 0 && entry.retryAt > 0 && ", "}
                      {entry.retryAt > 0 && (entry.retryAt <= data.serverTime ? "retry due now" : `retry due ${formatTime(entry.retryAt)}`)}
                    </p>}
                  </div>
                </li>
              )
            })}
          </ul>
          {data.failures.length > 8 && <Button variant="glass" className="min-h-11 justify-self-start" aria-expanded={showAllFailures} onClick={() => setShowAllFailures(!showAllFailures)}>
            {showAllFailures ? "Show fewer" : `Show all ${data.failures.length}`}
          </Button>}
        </>
      ) : <p className="text-sm text-muted-foreground">No outstanding failures.</p>}
    </section>
  )
}

/** The server logs (for people with logs.read) and the recent diagnostic events. */
export function LogsSection({ data }: { data: Diagnostics }) {
  const [filter, setFilter] = useState("")
  const needle = filter.trim().toLowerCase()
  const logs = data.logs.filter((entry) =>
    `${LOG_NAMES[entry.area] ?? entry.area} ${levelName(entry.level)}`.toLowerCase().includes(needle),
  )
  return (
    <div className="grid gap-7">
      <ServerLogs refresh={0} />
      <section aria-labelledby="diagnostic-events-heading" className="grid gap-3">
        <h3 id="diagnostic-events-heading" className="text-[0.9375rem] font-semibold">Recent diagnostic events</h3>
        <Input type="search" aria-label="Filter recent logs" placeholder="Filter" value={filter} onChange={(event) => setFilter(event.target.value)} />
        {logs.length ? (
          <ul className="divide-y divide-foreground/10">
            {logs.map((entry) => (
              <li key={entry.id} className="grid gap-0.5 py-2 sm:grid-cols-[1fr_auto]">
                <span className="text-sm">{LOG_NAMES[entry.area] ?? entry.area}</span>
                <span className="flex flex-wrap items-center gap-2 text-xs text-muted-foreground"><LogSeverity level={entry.level} />{formatTime(entry.at)}</span>
              </li>
            ))}
          </ul>
        ) : <p className="text-sm text-muted-foreground">{needle ? "No matching logs." : "No recent logs."}</p>}
      </section>
    </div>
  )
}
