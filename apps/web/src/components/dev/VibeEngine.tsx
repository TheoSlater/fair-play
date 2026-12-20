/** Vibe Engine: metadata coverage, recording matches and the engine's last pick, explained. */
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query"
import { toast } from "sonner"
import { Button } from "@/components/ui/button"
import { request } from "@/lib/api/client"
import { isRecord } from "@/lib/api/parse"
import { Meter, Tile } from "./Overview"

interface Part { name: string; score: number; weight: number; known: boolean }
interface Choice { title: string; artist: string; score: number; fit: number; lookahead: number; tempo: number; parts: Part[]; penalties: { name: string; factor: number }[] }
interface EngineStats {
  tracks: number
  coverage: Record<string, number>
  matches: Record<string, number>
  matchConfidence: number
  duplicateIsrcs: number
  unavailable: number
  failed: number
  tidal: {
    configured: boolean; scope: string; coolingUntil?: number
    /** The access tier TIDAL granted the app's token, e.g. THIRD_PARTY. */
    tier: string
    /** Per audio field, how TIDAL sent it in the last batch: absent (redacted), empty or set. */
    fields: Record<string, Record<string, number>>
    sampled: number
  }
  discovery: { playable: boolean; cached: number }
  /** The ReccoBeats audio-features lookup: how tracks were found, and those it couldn't describe. */
  features: { configured: boolean; matches: Record<string, number>; unknown: number; noId: number; failed: number; coolingUntil?: number }
  lastPick: { vibe: string; millis: number; picked: string; candidates: number; eligible: number; rejected: Record<string, number>; top: Choice[] } | null
}

const num = (v: unknown) => (typeof v === "number" && Number.isFinite(v) ? v : 0)
const str = (v: unknown) => (typeof v === "string" ? v : "")
const obj = (v: unknown): Record<string, unknown> => (isRecord(v) ? v : {})
const numbers = (v: unknown) => Object.fromEntries(Object.entries(obj(v)).map(([k, n]) => [k, num(n)]))
const list = (v: unknown): unknown[] => (Array.isArray(v) ? v : [])

const FIELDS = [["bpm", "tempo"], ["key", "key"], ["keyScale", "scale"], ["toneTags", "tones"]] as const

/** How TIDAL sent a field across the last batch: withheld when it left the field out of every track. */
export function fieldValue(counts: Record<string, number> | undefined, sampled: number): string {
  const c = counts ?? {}
  if ((c.absent ?? 0) >= sampled) return "Withheld"
  return `${c.set ?? 0} of ${sampled}`
}

export function parseEngineStats(value: unknown): EngineStats {
  const v = obj(value)
  const pick = isRecord(v.lastPick) ? v.lastPick : null
  const report = obj(pick?.report)
  return {
    tracks: num(v.tracks),
    coverage: numbers(v.coverage),
    matches: numbers(v.matches),
    matchConfidence: num(v.matchConfidence),
    duplicateIsrcs: num(v.duplicateIsrcs),
    unavailable: num(v.unavailable),
    failed: num(v.failed),
    tidal: {
      configured: obj(v.tidal).configured === true, scope: str(obj(v.tidal).scope),
      ...(num(obj(v.tidal).coolingUntil) ? { coolingUntil: num(obj(v.tidal).coolingUntil) } : {}),
      tier: str(obj(v.tidal).tier),
      fields: Object.fromEntries(Object.entries(obj(obj(v.tidal).fields)).map(([k, c]) => [k, numbers(c)])),
      sampled: num(obj(v.tidal).sampled),
    },
    discovery: { playable: obj(v.discovery).playable === true, cached: num(obj(v.discovery).cached) },
    features: {
      configured: obj(v.features).configured === true, matches: numbers(obj(v.features).matches),
      unknown: num(obj(v.features).unknown), noId: num(obj(v.features).noId), failed: num(obj(v.features).failed),
      ...(num(obj(v.features).coolingUntil) ? { coolingUntil: num(obj(v.features).coolingUntil) } : {}),
    },
    lastPick: pick && {
      vibe: str(pick.vibe), millis: num(pick.millis), picked: str(pick.picked),
      candidates: num(report.candidates), eligible: num(report.eligible), rejected: numbers(report.rejected),
      top: list(pick.top).filter(isRecord).map((c) => ({
        title: str(c.title), artist: str(c.artist), tempo: num(c.tempo),
        score: num(c.score), fit: num(c.fit), lookahead: num(c.lookahead),
        parts: list(c.parts).filter(isRecord).map((p) => ({ name: str(p.name), score: num(p.score), weight: num(p.weight), known: p.known === true })),
        penalties: list(c.penalties).filter(isRecord).map((p) => ({ name: str(p.name), factor: num(p.factor) })),
      })),
    },
  }
}

const COVERAGE: [string, string][] = [["audio", "Sound"], ["profiled", "Profiled"], ["tempo", "Tempo"], ["key", "Key"], ["modal", "Modal keys"], ["tones", "Tone tags"], ["isrc", "ISRC"], ["genres", "Genres"]]
const pct = (n: number) => `${Math.round(n * 100)}%`

export function VibeEngine() {
  const client = useQueryClient()
  const stats = useQuery({ queryKey: ["dev-vibe"], queryFn: ({ signal }) => request("/api/dev/vibe", parseEngineStats, { signal }), refetchInterval: 10_000, retry: false })
  const purge = useMutation({
    mutationFn: () => request("/api/dev/vibe/purge-tidal", (v) => num(obj(v).deleted), { body: {} }),
    onSuccess: (n) => { toast(`Deleted ${n} TIDAL readings`); void client.invalidateQueries({ queryKey: ["dev-vibe"] }) },
    onError: (error) => toast(error.message),
  })
  const data = stats.data
  if (!data) return <p role="status" className="text-sm text-muted-foreground">{stats.isError ? "Couldn’t load the engine figures." : "Loading…"}</p>
  const pick = data.lastPick
  return (
    <div className="grid gap-3">
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        {COVERAGE.map(([key, label]) => (
          <Tile key={key} label={label} value={pct(data.coverage[key] ?? 0)}>
            <Meter parts={[{ value: data.coverage[key] ?? 0, className: "bg-foreground/60" }]} />
          </Tile>
        ))}
        <Tile label="Match confidence" value={data.matchConfidence ? data.matchConfidence.toFixed(2) : "–"}
          note={Object.entries(data.matches).map(([how, n]) => `${how} ${n}`).join(", ") || "No matches"} />
      </div>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <Tile label="ReccoBeats" value={data.features.configured ? (data.features.coolingUntil ? "Paused" : "On") : "Off"}
          note={Object.entries(data.features.matches).map(([how, n]) => `${how} ${n}`).join(", ") || undefined} />
        <Tile label="Not found" value={data.features.unknown} note={data.features.failed ? `${data.features.failed} failed` : undefined} />
        <Tile label="No ID" value={data.features.noId} />
      </div>
      <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
        <Tile label="TIDAL" value={data.tidal.configured ? "On" : "Off"} note={data.tidal.configured ? `Scope: ${data.tidal.scope}` : undefined} />
        <Tile label="Unavailable" value={data.unavailable} note={data.failed ? `${data.failed} failed` : undefined} />
        <Tile label="Shared ISRCs" value={data.duplicateIsrcs} />
        <Tile label="Discovery" value={data.discovery.playable ? data.discovery.cached : "Off"} note={data.discovery.playable ? "cached tracks" : undefined} />
      </div>
      {data.tidal.configured && data.tidal.sampled > 0 && (
        <div className="grid grid-cols-2 gap-3 md:grid-cols-4">
          {FIELDS.map(([key, label]) => (
            <Tile key={key} label={`TIDAL ${label}`} value={fieldValue(data.tidal.fields[key], data.tidal.sampled)}
              note={data.tidal.tier ? `${data.tidal.tier} access` : undefined} />
          ))}
        </div>
      )}
      {data.tidal.configured && (
        <div>
          <Button variant="outline" size="sm" disabled={purge.isPending} onClick={() => purge.mutate()}>Delete TIDAL readings</Button>
        </div>
      )}
      <section aria-labelledby="pick-heading" className="grid gap-3 rounded-3xl bg-foreground/5 p-4">
        <div className="flex flex-wrap items-baseline justify-between gap-2">
          <h3 id="pick-heading" className="text-[0.9375rem] font-semibold">Last pick</h3>
          {pick && <span className="text-xs text-muted-foreground tabular-nums">{pick.vibe}, {pick.eligible} of {pick.candidates} eligible, {pick.millis.toFixed(1)} ms</span>}
        </div>
        {!pick ? <p className="text-sm text-muted-foreground">No studio vibe has picked a track yet.</p> : (
          <ol className="grid gap-2">
            {pick.top.map((c, i) => (
              <li key={`${c.title}-${i}`} className="grid gap-1.5 rounded-2xl bg-foreground/5 p-3">
                <div className="flex items-baseline gap-3">
                  <span className="min-w-0 flex-1 truncate text-sm">{c.title} <span className="text-muted-foreground">{c.artist}</span></span>
                  <span className="text-xs text-muted-foreground tabular-nums">fit {c.fit.toFixed(2)}, ahead {c.lookahead.toFixed(2)}, score {c.score.toFixed(3)}</span>
                </div>
                <div className="flex flex-wrap gap-1.5 text-xs tabular-nums">
                  {c.parts.map((p) => (
                    <span key={p.name} className="rounded-full bg-foreground/8 px-2 py-0.5">{p.name} {p.known ? p.score.toFixed(2) : "?"}</span>
                  ))}
                  {c.penalties.map((p) => (
                    <span key={p.name} className="rounded-full bg-red-400/12 px-2 py-0.5 text-red-200">{p.name} ×{p.factor.toFixed(2)}</span>
                  ))}
                </div>
              </li>
            ))}
          </ol>
        )}
        {pick && Object.keys(pick.rejected).length > 0 && (
          <p className="text-xs text-muted-foreground tabular-nums">Rejected: {Object.entries(pick.rejected).map(([why, n]) => `${why} ${n}`).join(", ")}</p>
        )}
      </section>
    </div>
  )
}
