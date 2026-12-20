/**
 * The live system section: the map, the events grouped by what caused them
 * (repeats folded with a count), and an inspector for the chosen group: every
 * step it took, and the details or state changes of one step.
 */
import { useMemo, useState } from "react"
import { cn } from "cn"
import { Button } from "@/components/ui/button"
import { KIND_COLOR, KIND_NAME, clockTime, formatMs, type DevStats, type TraceEvent, type TraceKind } from "./model"
import { groupEvents, interval, type TraceGroup } from "./groups"
import { nodeOf, personId } from "./map-layout"
import { SystemMap } from "./SystemMap"
import { useTraceState, type TraceStore } from "./use-dev"

const NODE_NAMES: Record<string, string> = {
  browsers: "Browser", browser: "Browser", api: "API", gw: "API", live: "Live state", state: "Live state", db: "Database", engine: "Engine",
  search: "Search", matcher: "Matcher", tagger: "Genre tagger", sync: "Library sync", volumio: "Volumio", discogs: "Discogs",
  listenbrainz: "ListenBrainz", lastfm: "Last.fm", merge: "Merge Conflict", tidal: "TIDAL", profiles: "Recording profiles", reccobeats: "ReccoBeats", features: "Audio features", art: "Artwork", google: "Google",
}
const name = (node: string, e: TraceEvent) => ((node === "browsers" || node === "browser") && e.person ? e.person : NODE_NAMES[node] ?? node)
const route = (e: TraceEvent) => (e.from === e.to ? name(e.from, e) : `${name(e.from, e)} → ${name(e.to, e)}`)
const KINDS = Object.keys(KIND_NAME) as TraceKind[]
const RECENT_SECONDS = 600
const byPerson = (e: TraceEvent) => e.from === "browsers" || e.to === "browser"

/** Whether an event passes through the map node picked. */
function touches(e: TraceEvent, node: string): boolean {
  if (node.startsWith("p:")) return byPerson(e) && personId(e.person) === node
  const ends = [nodeOf(e.from), nodeOf(e.to)]
  if (byPerson(e)) ends.push("gw")
  if (e.to === "browser") ends.push("state")
  return ends.includes(node)
}

const groupLabel = (g: TraceGroup) => (g.root.person && byPerson(g.root) ? `${g.root.person}: ` : "") + g.root.label
const formatInterval = (seconds: number) => (seconds < 1 ? "under a second" : seconds < 90 ? `${Math.round(seconds)}s` : `${Math.round(seconds / 60)} min`)

export function LiveSystem({ store, stats }: { store: TraceStore; stats: DevStats | undefined }) {
  const state = useTraceState(store)
  const [hidden, setHidden] = useState<Set<TraceKind>>(new Set())
  const [grouped, setGrouped] = useState(true)
  const [node, setNode] = useState<string | null>(null)
  const [chosen, setChosen] = useState<{ group: string; event: number } | null>(null)

  // Everyone following the live stream, and anyone who asked for something in the last ten minutes.
  const peopleKey = useMemo(() => {
    const names = new Set((stats?.viewers ?? []).map((n) => n || ""))
    const newest = state.events.at(-1)?.at ?? 0
    for (let i = state.events.length - 1; i >= 0; i--) {
      const e = state.events[i]
      if (newest - e.at > RECENT_SECONDS) break
      if (byPerson(e) && e.person !== "Matcher") names.add(e.person)
    }
    return JSON.stringify([...names].sort((a, b) => (a === "" ? 1 : b === "" ? -1 : a.localeCompare(b))).slice(0, 7))
  }, [stats?.viewers, state.events])
  const people = useMemo(() => JSON.parse(peopleKey) as string[], [peopleKey])

  const visible = useMemo(() => state.events.filter((e) => !hidden.has(e.kind) && (!node || touches(e, node))), [state.events, hidden, node])
  const groups = useMemo(() => groupEvents(visible).slice(0, 150), [visible])
  const flat = useMemo(() => visible.slice(-200).reverse(), [visible])
  const all = useMemo(() => (chosen ? groupEvents(state.events) : []), [chosen, state.events])

  const group = chosen ? groups.find((g) => g.key === chosen.group) ?? all.find((g) => g.key === chosen.group || g.events.some((e) => e.id === chosen.event)) : undefined
  const step = group?.events.find((e) => e.id === chosen?.event) ?? group?.root
  const pickGroup = (g: TraceGroup) => setChosen({ group: g.key, event: g.root.id })
  const pickEvent = (e: TraceEvent) => setChosen({ group: e.trace || `e${e.id}`, event: e.id })

  return (
    <div className="grid gap-3">
      <section aria-label="Live system" className="rounded-3xl bg-foreground/5 p-4">
        <SystemMap store={store} stats={stats} people={people} selected={node} onSelect={setNode} />
      </section>
      <div className="grid gap-3 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.1fr)]">
        <section aria-labelledby="events-heading" className="grid h-[32rem] grid-rows-[auto_auto_minmax(0,1fr)] gap-2.5 rounded-3xl bg-foreground/5 p-4">
          <div className="flex flex-wrap items-center justify-between gap-3">
            <div className="flex min-w-0 items-baseline gap-2">
              <h3 id="events-heading" className="text-[0.9375rem] font-semibold">Events</h3>
              {node && (
                <button type="button" onClick={() => setNode(null)} aria-label={`Show events everywhere, not only ${node.startsWith("p:") ? node.slice(2) : NODE_NAMES[node] ?? node}`}
                  className="truncate rounded-full bg-foreground/10 px-2 py-0.5 text-xs text-foreground outline-none hover:bg-foreground/15 focus-visible:ring-2 focus-visible:ring-ring/60">
                  {node.startsWith("p:") ? node.slice(2) : NODE_NAMES[node] ?? node} ✕
                </button>
              )}
            </div>
            <div className="flex items-center gap-2 text-xs text-muted-foreground">
              {state.paused && state.held > 0 && <span className="tabular-nums">{state.held} new</span>}
              <Button variant="glass" size="sm" onClick={() => setGrouped(!grouped)}>{grouped ? "Every event" : "Group by cause"}</Button>
              <Button variant="glass" size="sm" onClick={() => store.setPaused(!state.paused)}>{state.paused ? "Resume" : "Pause"}</Button>
            </div>
          </div>
          <div role="group" aria-label="Show events of these kinds" className="flex flex-wrap gap-1.5">
            {KINDS.map((kind) => {
              const on = !hidden.has(kind)
              return (
                <button key={kind} type="button" aria-pressed={on}
                  onClick={() => setHidden((previous) => { const next = new Set(previous); if (on) next.add(kind); else next.delete(kind); return next })}
                  className="inline-flex h-7 items-center gap-1.5 rounded-full bg-foreground/5 px-2.5 text-xs text-muted-foreground outline-none transition-colors duration-150 hover:bg-foreground/10 focus-visible:ring-2 focus-visible:ring-ring/60 aria-pressed:bg-foreground/10 aria-pressed:text-foreground">
                  <svg className="size-2" aria-hidden="true"><circle cx="4" cy="4" r="4" fill={on ? KIND_COLOR[kind] : "currentColor"} /></svg>{KIND_NAME[kind]}
                </button>
              )
            })}
          </div>
          <ul role="listbox" aria-label={grouped ? "Recent causes" : "Recent events"} className="-mx-2 min-h-0 overflow-y-auto overscroll-contain [scrollbar-width:thin]">
            {grouped ? groups.map((g) => {
              const every = interval(g.times)
              return (
                <li key={g.key} role="option" aria-selected={g.key === group?.key} tabIndex={0}
                  onClick={() => pickGroup(g)} onKeyDown={(event) => { if (event.key === "Enter" || event.key === " ") { event.preventDefault(); pickGroup(g) } }}
                  className="grid h-[42px] cursor-default grid-cols-[3.6rem_2.1rem_minmax(0,1fr)_auto] items-center gap-2 rounded-[0.625rem] px-2 text-[0.78rem] outline-none hover:bg-foreground/6 focus-visible:ring-2 focus-visible:ring-ring/60 aria-selected:bg-foreground/10">
                  <span className="text-muted-foreground tabular-nums">{clockTime(g.end)}</span>
                  <svg className="h-2 w-8" aria-hidden="true">
                    {g.kinds.slice(0, 4).map((kind, i) => <circle key={kind} cx={4 + i * 7} cy="4" r="3.5" fill={KIND_COLOR[kind]} />)}
                  </svg>
                  <span className="grid min-w-0">
                    <span className="truncate">{groupLabel(g)}</span>
                    <span className="truncate text-[0.7rem] text-muted-foreground">
                      {g.events.length === 1 ? route(g.root) : `${g.events.length} steps`}{every ? `, every ${formatInterval(every)}` : ""}
                    </span>
                  </span>
                  <span className="flex items-center gap-2 text-muted-foreground tabular-nums">
                    {g.repeats > 1 && <span className="rounded-full bg-foreground/10 px-1.5 text-[0.7rem] text-foreground">×{g.repeats}</span>}
                    {formatMs(Math.max(1, (g.end - g.start) * 1000))}
                  </span>
                </li>
              )
            }) : flat.map((e) => (
              <li key={e.id} role="option" aria-selected={e.id === step?.id} tabIndex={0}
                onClick={() => pickEvent(e)} onKeyDown={(event) => { if (event.key === "Enter" || event.key === " ") { event.preventDefault(); pickEvent(e) } }}
                className="grid h-[30px] cursor-default grid-cols-[3.6rem_0.5rem_minmax(0,1fr)_auto] items-center gap-2 rounded-[0.625rem] px-2 text-[0.78rem] outline-none hover:bg-foreground/6 focus-visible:ring-2 focus-visible:ring-ring/60 aria-selected:bg-foreground/10">
                <span className="text-muted-foreground tabular-nums">{clockTime(e.at)}</span>
                <svg className="size-2" aria-hidden="true"><circle cx="4" cy="4" r="4" fill={KIND_COLOR[e.kind]} /></svg>
                <span className="truncate">{e.person && byPerson(e) ? `${e.person}: ` : ""}{e.label}</span>
                <span className="text-muted-foreground tabular-nums">{e.ms !== null ? formatMs(e.ms) : ""}</span>
              </li>
            ))}
            {!(grouped ? groups.length : flat.length) && <li className="px-2 py-3 text-sm text-muted-foreground">{state.connected ? "Waiting for activity" : "Connecting"}</li>}
          </ul>
        </section>
        <Inspector group={group} step={step} onStep={(id) => group && setChosen({ group: group.key, event: id })} />
      </div>
    </div>
  )
}

function Inspector({ group, step, onStep }: { group: TraceGroup | undefined; step: TraceEvent | undefined; onStep: (id: number) => void }) {
  const steps = group?.events ?? []
  const start = group?.start ?? 0
  const end = Math.max(group?.end ?? 0, start + 0.05)
  const changes = step?.detail.changes ?? step?.detail.state
  const every = group ? interval(group.times) : null
  return (
    <section aria-labelledby="inspector-heading" className="grid h-[32rem] grid-rows-[auto_minmax(0,1fr)_minmax(0,0.9fr)] gap-3 rounded-3xl bg-foreground/5 p-4">
      <div className="grid gap-0.5">
        <h3 id="inspector-heading" className="truncate text-[0.9375rem] font-semibold">{group ? groupLabel(group) : "Pick a cause"}</h3>
        {group && (
          <span className="text-xs text-muted-foreground">
            {clockTime(group.start)}, {steps.length} {steps.length === 1 ? "step" : "steps"} in {formatMs(Math.max(1, (group.end - group.start) * 1000))}
            {group.repeats > 1 ? `. ${group.repeats} times${every ? `, about every ${formatInterval(every)}` : ""}` : ""}
          </span>
        )}
      </div>
      <ol aria-label="Steps" className="grid min-h-0 content-start gap-1 overflow-y-auto [scrollbar-width:thin]">
        {steps.map((e) => {
          const begin = e.at - (e.ms ?? 0) / 1000
          const left = Math.max(0, ((begin - start) / (end - start)) * 100)
          const width = Math.max(1.2, (((e.ms ?? 0) / 1000) / (end - start)) * 100)
          return (
            <li key={e.id}>
              <button type="button" aria-pressed={e.id === step?.id} onClick={() => onStep(e.id)}
                className="grid w-full grid-cols-[minmax(0,15rem)_minmax(0,1fr)_3.2rem] items-center gap-3 rounded-lg px-1.5 py-1 text-left text-xs outline-none hover:bg-foreground/6 focus-visible:ring-2 focus-visible:ring-ring/60 aria-pressed:bg-foreground/10">
                <span className="grid min-w-0">
                  <span className={cn("truncate", e.id === step?.id ? "text-foreground" : "text-muted-foreground")}>{e.label}</span>
                  <span className="truncate text-[0.68rem] text-muted-foreground/80">{route(e)}</span>
                </span>
                <span className="relative h-2 rounded-full bg-foreground/6">
                  <i className="absolute inset-y-0 block rounded-full" ref={(el) => {
                    if (!el) return
                    el.style.left = `${Math.min(98.8, left)}%`
                    el.style.width = `${Math.min(width, 100 - Math.min(98.8, left))}%`
                    el.style.background = KIND_COLOR[e.kind]
                  }} />
                </span>
                <span className="text-right text-muted-foreground tabular-nums">{e.ms !== null ? formatMs(e.ms) : ""}</span>
              </button>
            </li>
          )
        })}
      </ol>
      <div className="grid min-h-0 grid-rows-[auto_minmax(0,1fr)] gap-2">
        <h4 className="truncate text-xs text-muted-foreground">{step ? `${step.label}, ${changes ? "what changed" : "details"}` : "Details"}</h4>
        <pre className="m-0 overflow-auto rounded-2xl bg-black/25 p-3 font-mono text-[0.72rem] leading-relaxed text-muted-foreground [scrollbar-width:thin]">
          {step ? (changes && typeof changes === "object" ? <Diff changes={changes as Record<string, unknown>} /> : JSON.stringify({ ...step.detail, person: step.person || undefined, trace: step.trace || undefined }, null, 2)) : "–"}
        </pre>
      </div>
    </section>
  )
}

const show = (v: unknown) => (v === undefined || v === null ? "–" : typeof v === "string" ? v : JSON.stringify(v))

function Diff({ changes }: { changes: Record<string, unknown> }) {
  const rows = Object.entries(changes)
  if (!rows.length) return <>Nothing changed</>
  return (
    <>
      {rows.map(([key, value]) => {
        // A state push's changes are [before, after]; a publish's are the new value only.
        const pair: unknown[] = Array.isArray(value) && value.length === 2 ? value : [undefined, value]
        const [before, after] = pair
        return (
          <span key={key} className="block">
            {key}: {before !== undefined && <><span className="text-red-300 line-through decoration-red-300/50">{show(before)}</span> → </>}<span className="text-emerald-300">{show(after)}</span>
          </span>
        )
      })}
    </>
  )
}
