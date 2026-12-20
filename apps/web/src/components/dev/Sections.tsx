/** The playback state machine, search slots and matching sections. */
import { useMemo } from "react"
import { cn } from "cn"
import { ServiceIcon } from "@/components/brand/service-icon"
import { sourceName } from "@/lib/format"
import { KIND_COLOR, STATE_NAMES, clockTime, formatMs, unusualPhase, type DevStats, type TraceEvent } from "./model"
import { Meter, SlotCells, Tile } from "./Overview"
import { useTraceState, type TraceStore } from "./use-dev"

const S: Record<string, { x: number; y: number; w: number }> = {
  off: { x: 20, y: 40, w: 112 },
  waiting: { x: 200, y: 40, w: 136 },
  starting: { x: 404, y: 40, w: 136 },
  playing: { x: 608, y: 40, w: 136 },
  autoplay: { x: 200, y: 210, w: 136 },
  paused: { x: 608, y: 210, w: 136 },
}
const H = 54
const T = [
  { from: "off", to: "waiting", label: "start", d: "M132 58 H 200", at: [166, 58] },
  { from: "waiting", to: "off", label: "stop", d: "M200 80 H 132", at: [166, 80] },
  { from: "waiting", to: "starting", label: "next request", d: "M336 58 H 404", at: [370, 58] },
  { from: "starting", to: "waiting", label: "failed", d: "M404 80 H 336", at: [370, 80], fail: true },
  { from: "starting", to: "playing", label: "confirmed", d: "M540 67 H 608", at: [574, 67] },
  { from: "playing", to: "waiting", label: "track ended", d: "M676 40 C 676 2, 268 2, 268 40", at: [472, 12] },
  { from: "playing", to: "paused", label: "pause", d: "M660 94 V 210", at: [660, 128] },
  { from: "paused", to: "playing", label: "resume", d: "M692 210 V 94", at: [692, 178] },
  { from: "waiting", to: "autoplay", label: "queue empty", d: "M252 94 V 210", at: [252, 128] },
  { from: "autoplay", to: "waiting", label: "vibe off", d: "M284 210 V 94", at: [284, 178] },
  { from: "autoplay", to: "starting", label: "request arrives", d: "M336 237 C 420 237, 472 180, 472 94", at: [440, 205] },
] as const

const MARKERS = [["dev-a", "oklch(1 0 0 / .3)"], ["dev-a-next", "oklch(1 0 0 / .7)"], ["dev-a-last", "oklch(0.84 0.12 85)"], ["dev-a-fail", "oklch(0.7 0.17 25)"]] as const

export function Playback({ stats, store }: { stats: DevStats; store: TraceStore }) {
  const { engine, transitions } = stats
  const state = S[engine.mode] ? engine.mode : "off"
  const phase = unusualPhase(state, engine.phase)
  const last = transitions.at(-1)
  const reachable = new Set([state, ...T.filter((t) => t.from === state).map((t) => t.to)])
  const { events } = useTraceState(store)
  const start = useMemo(() => lastStart(transitions, events), [transitions, events])
  return (
    <div className="grid gap-3">
      <section aria-labelledby="machine-heading" className="dev-machine grid gap-3 rounded-3xl bg-foreground/5 p-4">
        <div className="flex flex-wrap items-baseline justify-between gap-x-4 gap-y-1">
          <h3 id="machine-heading" className="text-[0.9375rem] font-semibold">Playback state</h3>
          <span className="text-xs text-muted-foreground">Bright arrows are where it can go next. Stop goes to Off from anywhere.</span>
        </div>
        <svg viewBox="0 -10 760 290" role="img" aria-label={`Playback is ${STATE_NAMES[state]}`} className="block h-auto w-full max-w-4xl">
          <defs>
            {MARKERS.map(([id, color]) => (
              <marker key={id} id={id} viewBox="0 0 10 10" refX={9} refY={5} markerWidth={7} markerHeight={7} orient="auto-start-reverse"><path d="M0 0 10 5 0 10z" fill={color} /></marker>
            ))}
          </defs>
          {T.map((t) => {
            const next = t.from === state
            const isLast = !!last && last.from === t.from && last.to === t.to && last.to === state
            const fail = "fail" in t && t.fail
            return (
              <g key={t.label} className="dev-arrow" data-next={next || undefined} data-last={isLast || undefined} data-fail={fail || undefined}>
                <path d={t.d} markerEnd={`url(#${isLast ? "dev-a-last" : next ? (fail ? "dev-a-fail" : "dev-a-next") : "dev-a"})`} />
              </g>
            )
          })}
          {Object.entries(S).map(([id, s]) => (
            <g key={id} className="dev-state" data-state={id === state ? "current" : reachable.has(id) ? undefined : "far"} data-pulse={id === "starting" || undefined}>
              <rect x={s.x} y={s.y} width={s.w} height={H} rx={16} />
              <text x={s.x + s.w / 2} y={s.y + (id === state && phase ? 24 : 32)} textAnchor="middle">{STATE_NAMES[id]}</text>
              {id === state && phase && <text x={s.x + s.w / 2} y={s.y + 41} textAnchor="middle" className="text-[11.5px] font-medium opacity-60">{phase}</text>}
            </g>
          ))}
          {T.map((t) => {
            const w = t.label.length * 5.8 + 14
            const next = t.from === state
            const isLast = !!last && last.from === t.from && last.to === t.to && last.to === state
            return (
              <g key={t.label} className="dev-arrow" data-next={next || undefined} data-last={isLast || undefined}>
                <rect x={t.at[0] - w / 2} y={t.at[1] - 9} width={w} height={18} rx={9} />
                <text x={t.at[0]} y={t.at[1] + 3.5} textAnchor="middle">{t.label}</text>
              </g>
            )
          })}
        </svg>
      </section>

      <div className="grid gap-3 lg:grid-cols-2">
        <section aria-labelledby="now-heading" className="grid content-start gap-3 rounded-3xl bg-foreground/5 p-4">
          <h3 id="now-heading" className="text-[0.9375rem] font-semibold">Now</h3>
          <dl className="grid grid-cols-[7rem_minmax(0,1fr)] gap-x-4 gap-y-2 text-sm">
            <dt className="text-muted-foreground">State</dt><dd>{STATE_NAMES[state]}{phase ? `, ${phase}` : ""}</dd>
            <dt className="text-muted-foreground">Since</dt><dd className="tabular-nums">{last && last.to === state ? clockTime(last.at) : "–"}</dd>
            <dt className="text-muted-foreground">Track</dt><dd className="truncate">{engine.title ? `${engine.title}${engine.artist ? `, ${engine.artist}` : ""}` : "–"}</dd>
            <dt className="text-muted-foreground">For</dt><dd>{engine.requester || "–"}</dd>
            <dt className="text-muted-foreground">From</dt><dd className="flex items-center gap-2">{engine.service ? <><ServiceIcon service={engine.service} className="size-3.5" />{sourceName(engine.service === "spop" ? "spotify" : engine.service)}</> : "–"}</dd>
            {engine.error && <><dt className="text-muted-foreground">Problem</dt><dd className="text-red-300">{engine.error}</dd></>}
          </dl>
        </section>
        <section aria-labelledby="start-heading" className="grid content-start gap-3 rounded-3xl bg-foreground/5 p-4">
          <h3 id="start-heading" className="text-[0.9375rem] font-semibold">Last start, step by step</h3>
          {start ? (
            <ol className="grid gap-1.5">
              {start.steps.map((e) => (
                <li key={e.id} className="grid grid-cols-[minmax(0,13rem)_minmax(0,1fr)_3.5rem] items-center gap-3 text-xs">
                  <span className="truncate text-muted-foreground">{e.label}</span>
                  <span className="relative h-2 rounded-full bg-foreground/6">
                    <i className="absolute inset-y-0 block w-1.5 rounded-full" ref={(el) => {
                      if (!el) return
                      el.style.left = `${Math.min(98, ((e.at - start.from) / start.span) * 100)}%`
                      el.style.background = KIND_COLOR[e.kind]
                    }} />
                  </span>
                  <span className="text-right text-muted-foreground tabular-nums">+{formatMs((e.at - start.from) * 1000)}</span>
                </li>
              ))}
            </ol>
          ) : <p className="text-sm text-muted-foreground">No start since the console opened.</p>}
        </section>
      </div>

      <section aria-labelledby="transitions-heading" className="grid gap-3 rounded-3xl bg-foreground/5 p-4">
        <h3 id="transitions-heading" className="text-[0.9375rem] font-semibold">Changes</h3>
        {transitions.length ? (
          <ol className="grid gap-1">
            {[...transitions].reverse().slice(0, 15).map((t, i) => (
              <li key={`${t.at}-${i}`} className="grid grid-cols-[4.5rem_minmax(0,1fr)] gap-3 text-sm">
                <span className="text-muted-foreground tabular-nums">{clockTime(t.at)}</span>
                <span>{STATE_NAMES[t.from] ?? t.from} → {STATE_NAMES[t.to] ?? t.to}{t.reason && <span className="text-muted-foreground">, {t.reason.replaceAll("_", " ")}</span>}</span>
              </li>
            ))}
          </ol>
        ) : <p className="text-sm text-muted-foreground">No changes since Fair Play started.</p>}
      </section>
    </div>
  )
}

/** The events between the last move into Starting and the next state after it. */
function lastStart(transitions: DevStats["transitions"], events: TraceEvent[]) {
  const i = transitions.findLastIndex((t) => t.to === "starting")
  if (i < 0) return null
  const from = transitions[i].at
  const to = transitions[i + 1]?.at ?? from + 30
  const steps = events.filter((e) => e.at >= from - 0.05 && e.at <= to + 0.05 && e.kind !== "search" && e.from !== "browsers" && e.from !== "tagger" && e.from !== "matcher")
  if (!steps.length) return null
  return { from, span: Math.max(0.05, to - from), steps: steps.slice(0, 14) }
}

const OUTCOME: Record<string, string> = { done: "", busy: "Busy", cancelled: "Cancelled", failed: "Failed", yielded: "Gave slot away" }

export function Search({ stats }: { stats: DevStats }) {
  const plugins = Object.entries(stats.traffic.nodeMs).filter(([node]) => node.startsWith("plugin:"))
  return (
    <div className="grid gap-3">
      <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,13rem),1fr))] gap-3">
        <Tile label="Search slots" value={`${stats.slots.holders.length} of ${stats.slots.total} in use`}
          note={stats.slots.holders.length ? stats.slots.holders.join(", ") : "All free"}>
          <SlotCells total={stats.slots.total} holders={stats.slots.holders} />
        </Tile>
        {plugins.map(([node, ms]) => (
          <Tile key={node} label={`${node.slice(7)}, typical answer`} value={formatMs(ms)} note="Last minute" />
        ))}
      </div>
      <section aria-labelledby="searches-heading" className="grid gap-3 rounded-3xl bg-foreground/5 p-4">
        <h3 id="searches-heading" className="text-[0.9375rem] font-semibold">Recent searches</h3>
        {stats.searches.length ? (
          <div className="overflow-x-auto">
            <table className="w-full min-w-[36rem] text-sm tabular-nums">
              <thead className="text-left text-xs text-muted-foreground">
                <tr><th className="pb-2 font-normal">Time</th><th className="pb-2 font-normal">Who</th><th className="pb-2 font-normal">Search</th><th className="pb-2 font-normal">Waited</th><th className="pb-2 font-normal">Took</th><th className="pb-2 font-normal">Results</th><th className="pb-2 font-normal" /></tr>
              </thead>
              <tbody>
                {stats.searches.map((s, i) => (
                  <tr key={`${s.at}-${i}`} className="border-t border-foreground/8">
                    <td className="py-2 text-muted-foreground">{clockTime(s.at)}</td>
                    <td className={cn(s.who === "Matcher" && "text-muted-foreground")}>{s.who}</td>
                    <td className="max-w-64 truncate">{s.term}</td>
                    <td>{s.waitedMs > 50 ? formatMs(s.waitedMs) : "–"}</td>
                    <td>{formatMs(s.ms)}</td>
                    <td>{s.results}</td>
                    <td className={cn("text-xs", s.outcome === "failed" ? "text-red-300" : "text-muted-foreground")}>{OUTCOME[s.outcome] ?? s.outcome}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : <p className="text-sm text-muted-foreground">No searches since Fair Play started.</p>}
      </section>
    </div>
  )
}

export function Matching({ stats }: { stats: DevStats }) {
  return (
    <div className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,17rem),1fr))] gap-3">
      {stats.matching.map((s) => {
        const checked = s.matched + s.missed
        return (
          <Tile key={s.source} label={sourceName(s.source)} value={`${checked} of ${s.total} checked`}
            note={s.on ? `${s.matched} matched, ${s.missed} not found, ${s.total - checked} to go` : "Switched off"}>
            <Meter parts={[{ value: s.total ? s.matched / s.total : 0, className: "bg-emerald-300" }, { value: s.total ? s.missed / s.total : 0, className: "bg-foreground/30" }]} />
          </Tile>
        )
      })}
    </div>
  )
}
