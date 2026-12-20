import { CheckCircleIcon, ClockIcon, GaugeIcon, TagIcon, TerminalIcon, WarningCircleIcon } from "@phosphor-icons/react"
import type { parseDiagnostics } from "@/lib/api/parse"
import { ListenBrainzStatus } from "./ListenBrainzStatus"

type Diagnostics = ReturnType<typeof parseDiagnostics>

const stages: Record<string, string> = {
  preparing: "Preparing lookup",
  request: "Request in flight",
  response: "Checking response",
  pace: "Waiting for the next request slot",
  rate_limit: "Waiting for quota",
  deferred: "Queued",
  tagged: "Genres saved",
  no_match: "No match",
  retry: "Scheduled for retry",
  cancelled: "Lookup cancelled",
  error: "Save failed",
}

const clock = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit", second: "2-digit" })
const timeAt = (seconds: number) => clock.format(seconds * 1000)

export function GenreTaggingProgress({ data }: { data: Diagnostics }) {
  const { tagging, taggingActivity: { current, last, quota, listenBrainz }, serverTime } = data
  const completed = tagging.tagged + tagging.noMatch
  const portion = (count: number) => tagging.total > 0 ? Math.min(100, count / tagging.total * 100) : 0
  const waiting = current?.stage === "rate_limit" || current?.stage === "pace"
  const remainingWait = current?.waitUntil ? Math.max(0, Math.ceil(current.waitUntil - serverTime)) : 0
  const activeCaption = current
    ? current.stage === "rate_limit" && current.provider ? `Waiting for ${current.provider} quota` : stages[current.stage] ?? "Checking genres"
    : tagging.ready > 0
      ? "Ready for the next lookup"
      : tagging.waiting > 0 && tagging.nextRetry > 0
        ? `Waiting for retries · next at ${timeAt(tagging.nextRetry)}`
        : tagging.source ? "No lookups queued" : "No genre source configured"
  const ActivityIcon = waiting || !current ? ClockIcon : TerminalIcon

  return (
    <section aria-labelledby="tagging-heading" className="grid min-w-0 gap-4 rounded-3xl bg-foreground/5 p-4 ring-1 ring-inset ring-foreground/8 sm:p-5">
      <div className="flex flex-wrap items-start justify-between gap-2">
        <div>
          <h2 id="tagging-heading" className="font-heading text-xl">Genre tagging</h2>
          {tagging.source && <p className="text-sm text-muted-foreground">{tagging.source}</p>}
        </div>
        <p className="text-sm tabular-nums text-muted-foreground">
          <strong className="font-medium text-foreground">{completed.toLocaleString()}</strong> of {tagging.total.toLocaleString()} checked
        </p>
      </div>
      <div
        role="progressbar"
        aria-label="Genre tagging progress"
        aria-valuenow={completed}
        aria-valuemax={Math.max(1, tagging.total)}
        aria-valuetext={`${completed} of ${tagging.total} checked, ${tagging.tagged} tagged`}
        className="flex h-2.5 overflow-hidden rounded-full bg-foreground/10"
      >
        <div className="h-full bg-emerald-400 motion-safe:transition-[width]" style={{ width: `${portion(tagging.tagged)}%` }} />
        <div className="h-full bg-sky-300/55 motion-safe:transition-[width]" style={{ width: `${portion(tagging.noMatch)}%` }} />
      </div>
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {[
          { label: "Tagged", count: tagging.tagged, icon: CheckCircleIcon, tone: "text-emerald-300" },
          { label: "No match", count: tagging.noMatch, icon: TagIcon, tone: "text-sky-200" },
          { label: "Ready", count: tagging.ready, icon: TagIcon, tone: "text-muted-foreground" },
          { label: "Waiting", count: tagging.waiting, icon: ClockIcon, tone: "text-amber-200" },
        ].map(({ label, count, icon: Icon, tone }) => (
          <div key={label} className="rounded-xl bg-background/35 px-3 py-2">
            <dt className={`flex items-center gap-1.5 text-xs ${tone}`}><Icon size={16} aria-hidden="true" />{label}</dt>
            <dd className="text-lg font-medium tabular-nums">{count.toLocaleString()}</dd>
          </div>
        ))}
      </dl>
      {(tagging.discogs > 0 || tagging.artistTagged > 0 || tagging.artistQueued > 0 || tagging.failed > 0) && <div className="flex flex-wrap gap-x-4 gap-y-1 text-xs tabular-nums text-muted-foreground">
        {tagging.discogs > 0 && <span>{tagging.discogs.toLocaleString()} tagged by Discogs</span>}
        {tagging.artistTagged > 0 && <span>{tagging.artistTagged.toLocaleString()} tagged by artist styles</span>}
        {tagging.artistQueued > 0 && <span>{tagging.artistQueued.toLocaleString()} queued for artist styles</span>}
        {tagging.failed > 0 && (
          <span className="inline-flex items-center gap-1 text-amber-200">
            <WarningCircleIcon size={15} aria-hidden="true" />{tagging.failed.toLocaleString()} marked failed
          </span>
        )}
      </div>}
      <div className="grid min-w-0 gap-2 rounded-2xl bg-background/55 p-3 sm:p-4">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <p className={`inline-flex items-center gap-1.5 text-sm font-medium ${waiting ? "text-amber-200" : "text-sky-200"}`}>
            <ActivityIcon size={17} aria-hidden="true" />{activeCaption}
          </p>
          {current?.provider && <span className="rounded-full bg-foreground/8 px-2 py-1 text-xs text-muted-foreground">{current.provider}</span>}
        </div>
        {current && (
          <>
            <div className="min-w-0">
              <p className="break-words text-sm font-medium">{current.batch > 0 ? `${current.batch} tracks` : current.title || "Untitled track"}</p>
              <p className="break-words text-xs text-muted-foreground">{[current.artist, current.album].filter(Boolean).join(" · ")}</p>
            </div>
            {current.request && <code className="break-all rounded-lg bg-background/65 px-2.5 py-2 text-xs text-muted-foreground">{current.request}</code>}
            {remainingWait > 0 && <p className="text-xs tabular-nums text-muted-foreground">Resumes in {remainingWait}s</p>}
            {current.status > 0 && <p className="text-xs text-muted-foreground">HTTP {current.status}</p>}
          </>
        )}
        {quota && <p className="inline-flex items-center gap-1.5 text-xs tabular-nums text-muted-foreground">
          <GaugeIcon size={16} aria-hidden="true" />Discogs quota · {quota.remaining} of {quota.limit} requests remaining
        </p>}
      </div>
      {listenBrainz && <ListenBrainzStatus state={listenBrainz} queued={tagging.listenBrainzQueued} resolved={tagging.listenBrainzResolved} serverTime={serverTime} />}
      {last && (
        <div className="flex min-w-0 flex-wrap items-baseline justify-between gap-x-3 gap-y-1 text-xs text-muted-foreground">
          <p className="min-w-0 break-words">
            <span className="font-medium text-foreground">{stages[last.stage] ?? "Last lookup"}</span>
            {last.batch > 0 ? ` · ${last.batch} tracks` : last.title && ` · ${last.title}`}
            {last.message && ` · ${last.message}`}
          </p>
          <p className="shrink-0 tabular-nums">
            {[last.provider, last.status > 0 ? `HTTP ${last.status}` : "", last.updatedAt > 0 ? timeAt(last.updatedAt) : ""].filter(Boolean).join(" · ")}
          </p>
        </div>
      )}
    </section>
  )
}
