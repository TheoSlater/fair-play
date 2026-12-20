import { GaugeIcon, WarningCircleIcon } from "@phosphor-icons/react"
import type { parseDiagnostics } from "@/lib/api/parse"

type Diagnostics = ReturnType<typeof parseDiagnostics>
type ListenBrainz = NonNullable<Diagnostics["taggingActivity"]["listenBrainz"]>

const stages: Record<string, string> = {
  idle: "Idle",
  preparing: "Preparing batch",
  request: "Request in flight",
  response: "Checking response",
  pace: "Waiting for the next request slot",
  rate_limit: "Waiting for quota",
  tagged: "Batch saved",
  no_match: "Batch saved",
  retry: "Batch scheduled for retry",
  cancelled: "Batch cancelled",
  error: "Save failed",
}

const clock = new Intl.DateTimeFormat(undefined, { hour: "numeric", minute: "2-digit", second: "2-digit" })
const timeAt = (seconds: number) => clock.format(seconds * 1000)

export function ListenBrainzStatus({ state, queued, resolved, serverTime }: {
  state: ListenBrainz
  queued: number
  resolved: number
  serverTime: number
}) {
  const { batch, totals, quota } = state
  const remainingWait = state.waitUntil ? Math.max(0, Math.ceil(state.waitUntil - serverTime)) : 0
  const resetIn = quota?.resetAt ? Math.max(0, Math.ceil(quota.resetAt - serverTime)) : 0
  const running = batch && !batch.finishedAt

  return (
    <section aria-labelledby="listenbrainz-heading" className="grid min-w-0 gap-3 rounded-2xl bg-background/55 p-3 sm:p-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 id="listenbrainz-heading" className="text-sm font-medium">ListenBrainz</h3>
        <span className="rounded-full bg-foreground/8 px-2 py-1 text-xs text-muted-foreground">{stages[state.stage] ?? state.stage}</span>
      </div>
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        {[
          { label: "Queued", count: queued },
          { label: "Identified", count: resolved },
          { label: "Batches", count: totals.batches },
          { label: "Tagged", count: totals.tagged },
        ].map(({ label, count }) => (
          <div key={label} className="rounded-xl bg-background/35 px-3 py-2">
            <dt className="text-xs text-muted-foreground">{label}</dt>
            <dd className="text-lg font-medium tabular-nums">{count.toLocaleString()}</dd>
          </div>
        ))}
      </dl>
      {batch && (
        <div className="grid gap-1 text-xs tabular-nums text-muted-foreground">
          <p>
            <span className="font-medium text-foreground">{running ? "Current batch" : "Last batch"}</span>
            {` · ${batch.size} tracks · ${batch.matched} matched · ${batch.reused} known · ${batch.rejected} rejected · ${batch.unmatched} no match · ${batch.tagged} tagged`}
          </p>
          {batch.searched > 0 && <p>{batch.searched} searched individually</p>}
          {batch.tagged > 0 && <p>Recording {batch.recording} · Release group {batch.releaseGroup} · Artist {batch.artist}</p>}
          {batch.finishedAt > 0 && <p>Finished {timeAt(batch.finishedAt)}</p>}
        </div>
      )}
      {state.request && <code className="break-all rounded-lg bg-background/65 px-2.5 py-2 text-xs text-muted-foreground">{state.request}</code>}
      {remainingWait > 0 && <p className="text-xs tabular-nums text-muted-foreground">Resumes in {remainingWait}s</p>}
      {quota && <p className="inline-flex items-center gap-1.5 text-xs tabular-nums text-muted-foreground">
        <GaugeIcon size={16} aria-hidden="true" />ListenBrainz quota · {quota.remaining} of {quota.limit} requests remaining{resetIn > 0 && ` · resets in ${resetIn}s`}
      </p>}
      {totals.batches > 0 && <p className="text-xs tabular-nums text-muted-foreground">
        Since restart · {totals.matched + totals.reused} matched · {totals.rejected} rejected · {totals.unmatched} no match
      </p>}
      {state.error && <p className="inline-flex items-start gap-1.5 break-words text-xs text-amber-200">
        <WarningCircleIcon size={15} className="mt-px shrink-0" aria-hidden="true" />{state.error}{state.errorAt > 0 && ` · ${timeAt(state.errorAt)}`}
      </p>}
      {batch && batch.rejections.length > 0 && (
        <ul aria-label="Rejected matches" className="grid gap-1 text-xs text-muted-foreground">
          {batch.rejections.map((row, index) => (
            <li key={index} className="break-words">
              <span className="text-foreground">{row.artist} – {row.title}</span> · {row.found}
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}
