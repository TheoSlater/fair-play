/** The overview: the jukebox, its traffic, how close it is to a limit, and the Pi. */
import type { ReactNode } from "react"
import { cn } from "cn"
import type { parseDiagnostics } from "@/lib/api/parse"
import { STATE_NAMES, formatBytes, formatDuration, formatMs, type DevStats } from "./model"

type Diagnostics = ReturnType<typeof parseDiagnostics>
export type DevSection = "system" | "overview" | "playback" | "search" | "matching" | "tagging" | "vibe" | "problems" | "logs" | "record"

export function Tile({ label, value, note, children, onClick, className }: {
  label: string; value: ReactNode; note?: ReactNode; children?: ReactNode; onClick?: () => void; className?: string
}) {
  const body = (
    <>
      <span className="text-xs text-muted-foreground">{label}</span>
      <span className="text-[1.375rem] leading-tight font-semibold tabular-nums">{value}</span>
      {note && <span className="text-xs text-muted-foreground tabular-nums">{note}</span>}
      {children}
    </>
  )
  const style = cn("grid min-w-0 content-start gap-1.5 rounded-3xl bg-foreground/5 p-4 text-left", className)
  return onClick ? (
    <button type="button" onClick={onClick} className={cn(style, "outline-none transition-colors duration-150 hover:bg-foreground/8 focus-visible:ring-[3px] focus-visible:ring-ring/50")}>{body}</button>
  ) : <div className={style}>{body}</div>
}

export function Meter({ parts }: { parts: { value: number; className: string }[] }) {
  return (
    <span className="mt-1.5 flex h-1.5 overflow-hidden rounded-full bg-foreground/8">
      {parts.map((part, i) => <i key={i} className={cn("block h-full transition-[flex-grow] duration-500", part.className)} ref={(el) => { if (el) el.style.flexGrow = String(Math.max(0, part.value)) }} />)}
      <i className="block h-full" ref={(el) => { if (el) el.style.flexGrow = String(Math.max(0, 1 - parts.reduce((n, p) => n + p.value, 0))) }} />
    </span>
  )
}

export function Spark({ values, max }: { values: number[]; max?: number }) {
  const top = max ?? Math.max(1, ...values)
  return (
    <span aria-hidden="true" className="mt-2 flex h-7 items-end gap-0.5">
      {values.map((v, i) => (
        <i key={i} className="block min-w-0 flex-1 rounded-sm bg-foreground/22" ref={(el) => { if (el) el.style.height = `${Math.max(6, Math.min(100, (v / top) * 100))}%` }} />
      ))}
    </span>
  )
}

function Section({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section className="grid gap-2.5">
      <h3 className="pl-1 text-[0.8125rem] font-semibold text-muted-foreground">{title}</h3>
      <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3 xl:grid-cols-5">{children}</div>
    </section>
  )
}

const pct = (part: number, whole: number) => (whole > 0 ? part / whole : 0)

export function Overview({ stats, diagnostics, go }: { stats: DevStats; diagnostics: Diagnostics | undefined; go: (section: DevSection) => void }) {
  const { system: sys, traffic, engine } = stats
  const busy = stats.slots.holders.length
  const matching = stats.matching.filter((s) => s.on)
  const matchTotal = matching.reduce((n, s) => n + s.total, 0)
  const matched = matching.reduce((n, s) => n + s.matched, 0)
  const missed = matching.reduce((n, s) => n + s.missed, 0)
  const tagging = diagnostics?.tagging
  const problems = diagnostics?.failures.length ?? 0
  const limits = [
    { name: "Search slots", value: pct(busy, stats.slots.total), say: `${busy} of ${stats.slots.total}` },
    ...(sys.available ? [
      { name: "CPU", value: sys.cpu / 100, say: `${Math.round(sys.cpu)}%` },
      { name: "Disk wait", value: sys.ioWait / 100, say: `${Math.round(sys.ioWait)}%` },
      { name: "Memory", value: pct(sys.memUsed, sys.memTotal), say: `${Math.round(pct(sys.memUsed, sys.memTotal) * 100)}%` },
    ] : []),
    { name: "Volumio round trip", value: Math.min(1, traffic.volumioMs / 500), say: traffic.volumioMs ? `${formatMs(traffic.volumioMs)} of 500ms` : "–" },
  ]
  const worst = limits.reduce((a, b) => (b.value > a.value ? b : a))
  const word = worst.value > 0.85 ? "Tight" : worst.value > 0.6 ? "Busy" : worst.value > 0.35 ? "Comfortable" : "Plenty"

  return (
    <div className="grid gap-6">
      <Section title="Jukebox">
        <Tile label="Playback" value={STATE_NAMES[engine.mode] ?? engine.mode} onClick={() => go("playback")}
          note={engine.title ? `${engine.title}${engine.requester ? `, for ${engine.requester}` : ""}` : undefined} />
        <Tile label="Search slots" value={`${busy} of ${stats.slots.total} in use`} onClick={() => go("search")}>
          <SlotCells total={stats.slots.total} holders={stats.slots.holders} />
        </Tile>
        <Tile label="Matching" value={`${matched + missed} of ${matchTotal} checked`} onClick={() => go("matching")}
          note={matching.length ? `${matched} matched` : "No source is on"}>
          <Meter parts={[{ value: pct(matched, matchTotal), className: "bg-emerald-300" }, { value: pct(missed, matchTotal), className: "bg-foreground/30" }]} />
        </Tile>
        <Tile label="Genre tagging" value={tagging ? `${tagging.tagged + tagging.noMatch} of ${tagging.total} checked` : "–"} onClick={() => go("tagging")}
          note={tagging?.source}>
          {tagging && <Meter parts={[{ value: pct(tagging.tagged, tagging.total), className: "bg-emerald-300" }, { value: pct(tagging.noMatch, tagging.total), className: "bg-foreground/30" }]} />}
        </Tile>
        <Tile label="Problems" value={`${problems} open`} onClick={() => go("problems")} />
      </Section>

      <Section title="Traffic">
        <Tile label="Requests in" value={`${traffic.inPerSec.toFixed(1)}/s`} note={`p50 ${formatMs(traffic.inP50)}, p95 ${formatMs(traffic.inP95)}`}>
          <Spark values={traffic.inHistory} />
        </Tile>
        <Tile label="Calls out" value={`${traffic.outPerSec.toFixed(1)}/s`} note="Volumio and other services">
          <Spark values={traffic.outHistory} />
        </Tile>
        <Tile label="Volumio round trip" value={traffic.volumioMs ? formatMs(traffic.volumioMs) : "–"}
          note={stats.volumio.connected ? stats.volumio.lastUpdate !== null ? `Last update ${formatDuration(stats.volumio.lastUpdate)} ago` : "Connected" : "Disconnected"}>
          <Spark values={traffic.volumioHistory} max={400} />
        </Tile>
        <Tile label="Live stream" value={`${stats.browsers} ${stats.browsers === 1 ? "browser" : "browsers"}`} />
        <Tile label="Errors, last 5 min" value={traffic.errors}
          note={`Volumio ${traffic.errorsBy.volumio ?? 0}, other services ${traffic.errorsBy.services ?? 0}, API ${traffic.errorsBy.api ?? 0}`} />
      </Section>

      <section className="grid gap-2.5">
        <h3 className="pl-1 text-[0.8125rem] font-semibold text-muted-foreground">Load</h3>
        <div className="grid gap-4 rounded-3xl bg-foreground/5 p-4">
          <div className="grid items-center gap-3 md:grid-cols-[14rem_minmax(0,1fr)] md:gap-6">
            <div className="grid gap-1">
              <span className="text-xs text-muted-foreground">Headroom</span>
              <span className="text-[1.375rem] leading-tight font-semibold">{word}</span>
              <span className="text-xs text-muted-foreground">{worst.value > 0.35 ? `${worst.name} is closest to its limit` : "Nothing is close to a limit"}</span>
            </div>
            <span className="h-3 overflow-hidden rounded-full bg-foreground/8">
              <i className={cn("block h-full origin-left rounded-full transition-[transform,background-color] duration-500",
                word === "Tight" ? "bg-red-400" : word === "Busy" ? "bg-amber-300" : "bg-emerald-300")}
                ref={(el) => { if (el) el.style.transform = `scaleX(${Math.max(0.03, Math.min(1, worst.value))})` }} />
            </span>
          </div>
          <ul className="grid grid-cols-[repeat(auto-fill,minmax(min(100%,18rem),1fr))] gap-x-7 gap-y-2.5">
            {limits.map((l) => (
              <li key={l.name} className="grid grid-cols-[8rem_minmax(0,1fr)_7.5rem] items-center gap-3 text-xs">
                <span className="text-muted-foreground">{l.name}</span>
                <span className="h-1.5 overflow-hidden rounded-full bg-foreground/8">
                  <i className={cn("block h-full origin-left transition-transform duration-500", l.value > 0.85 ? "bg-amber-300" : "bg-sky-300")}
                    ref={(el) => { if (el) el.style.transform = `scaleX(${Math.max(0.02, Math.min(1, l.value))})` }} />
                </span>
                <span className="text-right text-muted-foreground tabular-nums">{l.say}</span>
              </li>
            ))}
          </ul>
        </div>
      </section>

      <Section title={sys.available ? "Pi" : "Pi, not available on this machine"}>
        {sys.available && <>
          <Tile label="CPU" value={`${Math.round(sys.cpu)}%`}>
            <span aria-hidden="true" className="mt-2 grid h-6 gap-1" ref={(el) => { if (el) el.style.gridTemplateColumns = `repeat(${Math.max(1, sys.cores.length)}, 1fr)` }}>
              {sys.cores.map((core, i) => (
                <span key={i} className="relative overflow-hidden rounded bg-foreground/8">
                  <i className="absolute inset-x-0 bottom-0 block bg-sky-300 transition-[height] duration-500" ref={(el) => { if (el) el.style.height = `${core}%` }} />
                </span>
              ))}
            </span>
          </Tile>
          <Tile label="Load average" value={sys.load[0]?.toFixed(2) ?? "–"} note={sys.load.length > 2 ? `5 min ${sys.load[1].toFixed(2)}, 15 min ${sys.load[2].toFixed(2)}, ${sys.coreCount} cores` : undefined} />
          <Tile label="Temperature" value={sys.tempC !== null ? `${Math.round(sys.tempC)}°C` : "–"}
            note={sys.throttled === null ? undefined : sys.throttled ? "Throttled or under-voltage since boot" : "No throttling since boot"} />
          <Tile label="Memory" value={`${formatBytes(sys.memUsed)} of ${formatBytes(sys.memTotal)}`} note={`${formatBytes(sys.memCache)} cache, swap ${sys.swapUsed ? formatBytes(sys.swapUsed) : "unused"}`}>
            <Meter parts={[{ value: pct(sys.memUsed, sys.memTotal), className: "bg-sky-300" }, { value: pct(sys.memCache, sys.memTotal), className: "bg-sky-300/35" }]} />
          </Tile>
          <Tile label="Disk wait" value={`${Math.round(sys.ioWait)}%`} note="Time waiting on the SD card" />
          <Tile label={`Storage, ${sys.diskPath.split("/").slice(-2).join("/")}`} value={`${formatBytes(sys.diskUsed)} of ${formatBytes(sys.diskTotal)}`}>
            <Meter parts={[{ value: pct(sys.diskUsed, sys.diskTotal), className: "bg-emerald-300" }]} />
          </Tile>
          <Tile label="Network" value={`${formatBytes(sys.netIn)}/s in`} note={`${formatBytes(sys.netOut)}/s out${sys.netName ? `, on ${sys.netName}` : ""}`} />
          <Tile label="Uptime" value={formatDuration(sys.uptime)} note={`Fair Play up ${formatDuration(stats.serverTime - sys.serverStart)}`} />
          <div className="grid min-w-0 content-start gap-2 rounded-3xl bg-foreground/5 p-4 sm:col-span-2">
            <span className="text-xs text-muted-foreground">Processes</span>
            <table className="w-full text-xs tabular-nums">
              <thead className="text-left text-muted-foreground"><tr><th className="pb-1.5 font-normal">Name</th><th className="pb-1.5 font-normal">CPU</th><th className="pb-1.5 font-normal">Memory</th></tr></thead>
              <tbody>
                {sys.processes.map((p) => <tr key={p.name} className="border-t border-foreground/8"><td className="py-1.5">{p.name}</td><td>{p.cpu}%</td><td>{formatBytes(p.memory)}</td></tr>)}
              </tbody>
            </table>
          </div>
        </>}
      </Section>
    </div>
  )
}

export function SlotCells({ total, holders }: { total: number; holders: string[] }) {
  return (
    <span aria-hidden="true" className="mt-2 flex gap-1">
      {Array.from({ length: total }, (_, i) => (
        <i key={i} className={cn("block h-2 flex-1 rounded-full transition-colors duration-300",
          holders[i] === "Matcher" ? "bg-sky-300" : holders[i] ? "bg-amber-300" : "bg-foreground/10")} />
      ))}
    </span>
  )
}
