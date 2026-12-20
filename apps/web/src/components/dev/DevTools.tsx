/**
 * The developer console, shown as the Developer tab in Settings: the whole
 * system live (every request, call out and state change as it happens), an
 * overview of the jukebox, its traffic, load and the Pi, a section each for
 * playback, search, matching, genre tagging, problems and logs, and the
 * Track Record launcher. It streams only while shown.
 */
import { useQuery } from "@tanstack/react-query"
import { useState } from "react"
import { cn } from "cn"
import { LogsSection, ProblemsSection } from "@/components/shell/DeveloperPanel"
import { GenreTaggingProgress } from "@/components/shell/GenreTaggingProgress"
import { Pill, PillNav, SideGroup, SideItem, SideLayout, SideNav } from "@/components/shell/SideNav"
import { api } from "@/lib/api/endpoints"
import type { parseDiagnostics } from "@/lib/api/parse"
import { RecordLauncher } from "@/components/record/RecordLauncher"
import { useInstance } from "@/hooks/use-instance"
import { useSettings } from "@/providers/settings"
import { LiveSystem } from "./LiveSystem"
import { STATE_NAMES, type DevStats } from "./model"
import { Overview, type DevSection } from "./Overview"
import { Matching, Playback, Search } from "./Sections"
import { VibeEngine } from "./VibeEngine"
import { useDevStats, useTraceState, useTraceStream, type TraceStore } from "./use-dev"
import "./dev.css"

type Diagnostics = ReturnType<typeof parseDiagnostics>

const SECTIONS: { id: DevSection; label: string; group?: string }[] = [
  { id: "system", label: "Live system" },
  { id: "overview", label: "Overview" },
  { id: "playback", label: "Playback", group: "Jukebox" },
  { id: "search", label: "Search", group: "Jukebox" },
  { id: "matching", label: "Matching", group: "Jukebox" },
  { id: "tagging", label: "Genre tagging", group: "Jukebox" },
  { id: "vibe", label: "Vibe Engine", group: "Jukebox" },
  { id: "problems", label: "Problems", group: "Health" },
  { id: "logs", label: "Logs", group: "Health" },
  { id: "record", label: "Track Record", group: "Tools" },
]

/** The console's data, shared by its body and the status beside the dialog title. */
export function useDevConsole(open: boolean) {
  const store = useTraceStream(open)
  const stats = useDevStats(open)
  return { store, stats }
}

export function DevConsole({ store, stats }: ReturnType<typeof useDevConsole>) {
  const [section, setSection] = useState<DevSection>("system")
  const diagnostics = useQuery({
    queryKey: ["diagnostics"],
    queryFn: ({ signal }) => api.diagnostics(signal),
    refetchInterval: ({ state: { data } }) => (data && (data.taggingActivity.current || data.tagging.ready > 0) ? 1500 : 15_000),
    retry: false,
  })
  const problems = diagnostics.data?.failures.length ?? 0
  return (
    <SideLayout nav={<Nav section={section} setSection={setSection} problems={problems} />}>
      <PillNav label="Developer sections">
        {SECTIONS.map(({ id, label }) => <Pill key={id} current={section === id} onClick={() => setSection(id)}>{label}</Pill>)}
      </PillNav>
      <Body section={section} store={store} stats={stats.data} error={stats.isError} diagnostics={diagnostics.data} go={setSection} />
    </SideLayout>
  )
}

function Nav({ section, setSection, problems }: { section: DevSection; setSection: (s: DevSection) => void; problems: number }) {
  const { update } = useSettings()
  const groups = [undefined, "Jukebox", "Health", "Tools"]
  return (
    <SideNav label="Developer">
      {groups.map((group) => (
        <SideGroup key={group ?? "top"} title={group}>
          {SECTIONS.filter((s) => s.group === group).map(({ id, label }) => (
            <SideItem key={id} current={section === id} onClick={() => setSection(id)} count={id === "problems" && problems ? problems : undefined}>{label}</SideItem>
          ))}
        </SideGroup>
      ))}
      <SideGroup>
        <SideItem onClick={() => update({ developer: false })}>Turn off developer mode</SideItem>
      </SideGroup>
    </SideNav>
  )
}

function Body({ section, store, stats, error, diagnostics, go }: {
  section: DevSection; store: TraceStore; stats: DevStats | undefined; error: boolean
  diagnostics: Diagnostics | undefined; go: (s: DevSection) => void
}) {
  if (section === "system") return <LiveSystem store={store} stats={stats} />
  if (section === "record") return <RecordSection />
  if (section === "vibe") return <VibeEngine />
  const loading = <p role="status" className="text-sm text-muted-foreground">{error ? "Couldn’t load the developer figures." : "Loading…"}</p>
  if (section === "tagging" || section === "problems" || section === "logs") {
    if (!diagnostics) return loading
    if (section === "tagging") return <GenreTaggingProgress data={diagnostics} />
    if (section === "problems") return <ProblemsSection data={diagnostics} />
    return <LogsSection data={diagnostics} />
  }
  if (!stats) return loading
  if (section === "overview") return <Overview stats={stats} diagnostics={diagnostics} go={go} />
  if (section === "playback") return <Playback stats={stats} store={store} />
  if (section === "search") return <Search stats={stats} />
  return <Matching stats={stats} />
}

export function DevStatus({ store, stats }: { store: TraceStore; stats: DevStats | undefined }) {
  const { connected } = useTraceState(store)
  const pills: [string, boolean | null][] = [
    ["Live stream", connected],
    ["Volumio", stats ? stats.volumio.connected : null],
  ]
  return (
    <div className="hidden items-center gap-2 md:flex">
      {pills.map(([label, ok]) => (
        <span key={label} className={cn("inline-flex h-8 items-center gap-2 rounded-full px-3 text-xs",
          ok === null ? "bg-foreground/8 text-muted-foreground" : ok ? "bg-emerald-400/12 text-emerald-200" : "bg-red-400/12 text-red-200")}>
          <svg className="size-1.5" aria-hidden="true"><circle cx="3" cy="3" r="3" fill="currentColor" /></svg>{label}
        </span>
      ))}
      {stats && <span className="inline-flex h-8 items-center rounded-full bg-foreground/8 px-3 text-xs">{STATE_NAMES[stats.engine.mode] ?? stats.engine.mode}</span>}
      {stats && <span className="inline-flex h-8 items-center rounded-full bg-foreground/8 px-3 text-xs tabular-nums">Search {stats.slots.holders.length} of {stats.slots.total}</span>}
    </div>
  )
}

function RecordSection() {
  const { record } = useInstance()
  return record ? <RecordLauncher /> : <p className="text-sm text-muted-foreground">Track Record is switched off.</p>
}
