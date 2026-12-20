import { useQuery } from "@tanstack/react-query"
import { CaretDownIcon, CircleIcon, InfoIcon, WarningCircleIcon, WarningIcon } from "@phosphor-icons/react"
import { useId, useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { ResponseShapeError, isRecord } from "@/lib/api/parse"
import { request } from "@/lib/api/client"
import { useIdentity } from "@/providers/identity"

const levels = [
  { label: "Error", value: "error", level: 8, icon: WarningCircleIcon, tone: "text-red-300 bg-red-500/12" },
  { label: "Warning", value: "warn", level: 4, icon: WarningIcon, tone: "text-amber-200 bg-amber-500/12" },
  { label: "Info", value: "info", level: 0, icon: InfoIcon, tone: "text-sky-200 bg-sky-500/12" },
  { label: "Debug", value: "debug", level: -4, icon: CircleIcon, tone: "text-muted-foreground bg-foreground/8" },
]

export function LogSeverity({ level }: { level: number }) {
  const { label, icon: Icon, tone } = levels.find((entry) => level >= entry.level) ?? levels[3]
  return <span className={`inline-flex w-fit shrink-0 items-center gap-1 rounded-full px-2 py-1 text-xs font-medium ${tone}`}>
    <Icon size={15} aria-hidden="true" />{label}
  </span>
}

const LOGS_PERMISSION = "logs.read"

function parseLogs(data: unknown) {
  if (!isRecord(data) || !Array.isArray(data.items)) throw new ResponseShapeError("logs")
  return { entries: data.items.filter(isRecord), totalPages: Number(data.totalPages) }
}

function loadLogs(page: number, search: string, level: string, signal: AbortSignal) {
  const params = new URLSearchParams({ page: String(page) })
  if (level) params.set("level", level)
  if (search) params.set("q", search)
  return request(`/api/admin/logs?${params}`, parseLogs, { signal })
}

/** The server's logs, for people who may read them (logs.read). */
export function ServerLogs({ refresh }: { refresh: number }) {
  const { identity } = useIdentity()
  const allowed = identity?.permissions?.includes(LOGS_PERMISSION) ?? false
  const [level, setLevel] = useState("")
  const [search, setSearch] = useState("")
  const [draft, setDraft] = useState("")
  const [page, setPage] = useState(1)
  const instance = useId()
  const logs = useQuery({
    queryKey: ["server-logs", instance, identity?.id, refresh, page, search, level],
    queryFn: ({ signal }) => loadLogs(page, search, level, signal),
    enabled: allowed,
    gcTime: 0,
    retry: false,
  })

  if (!allowed) return null
  return <section aria-labelledby="logs-heading" className="grid min-w-0 gap-3">
    <div className="flex flex-wrap items-center justify-between gap-2">
      <h2 id="logs-heading" className="font-heading text-xl">Server logs</h2>
    </div>
    <>
        <form className="flex flex-wrap items-center gap-2" onSubmit={(event) => {
          event.preventDefault()
          setSearch(draft.trim())
          setPage(1)
        }}>
          <Input type="search" className="min-h-11 min-w-40 flex-1" aria-label="Search server logs" placeholder="Search messages and log data…" value={draft} maxLength={200} onChange={(event) => {
            setDraft(event.target.value)
            if (!event.target.value) {
              setSearch("")
              setPage(1)
            }
          }} />
          <Button type="submit" variant="glass" className="min-h-11">Search</Button>
          <select aria-label="Log severity" className="min-h-11 rounded-full bg-background px-3 text-sm ring-1 ring-foreground/15" value={level} onChange={(event) => {
            setLevel(event.target.value)
            setPage(1)
          }}>
            <option value="">All severities</option>
            {levels.map(({ label, value }) => <option key={value} value={value}>{label}</option>)}
          </select>
        </form>
        {logs.isPending && <p role="status" className="text-sm text-muted-foreground">Loading logs…</p>}
        {logs.isError && <p role="status" className="text-sm text-red-300">Couldn’t load server logs.</p>}
        {logs.data?.entries.length === 0 && <p className="text-sm text-muted-foreground">No matching logs.</p>}
        <div className="grid min-w-0 gap-2">
          {logs.data?.entries.map((entry) => (
            <details key={String(entry.id)} className="group min-w-0 rounded-2xl bg-foreground/5">
              <summary className="flex min-h-11 cursor-pointer list-none flex-wrap items-center gap-2 rounded-2xl p-3 marker:content-none">
                <LogSeverity level={Number(entry.level)} />
                <span className="min-w-28 flex-1 break-words text-sm font-medium">{String(entry.message)}</span>
                <time className="text-xs text-muted-foreground" dateTime={String(entry.created).replace(" ", "T")}>
                  {new Date(String(entry.created).replace(" ", "T")).toLocaleString()}
                </time>
                <CaretDownIcon className="group-open:rotate-180" aria-hidden="true" />
              </summary>
              {isRecord(entry.data) && typeof entry.data.error === "string" && (
                <p className="break-words px-3 pb-2 text-sm text-muted-foreground">{String(entry.data.error)}</p>
              )}
              <pre className="m-3 max-h-80 overflow-auto rounded-xl bg-background/75 p-3 text-xs leading-relaxed" tabIndex={0} aria-label="Full log entry">{JSON.stringify(entry, null, 2)}</pre>
            </details>
          ))}
        </div>
        {logs.data && (page > 1 || logs.data.totalPages > 1) && (
          <nav className="flex flex-wrap items-center justify-between gap-2 text-sm" aria-label="Log pages">
            <Button variant="glass" className="min-h-11" disabled={page === 1} onClick={() => setPage(page - 1)}>Previous</Button>
            <span className="text-muted-foreground">Page {page} of {Math.max(1, logs.data.totalPages)}</span>
            <Button variant="glass" className="min-h-11" disabled={page >= logs.data.totalPages} onClick={() => setPage(page + 1)}>Next</Button>
          </nav>
        )}
      </>
  </section>
}
