import { useTerms } from "@/hooks/use-instance"
/**
 * Vibe Studio: describe the music in your own words ("groovy, fairly
 * chilled, jazzy, with a bit of movement") and the studio reads them into
 * engine settings, with an LED panel playing the result and a live preview
 * of the session. Fine tune shows those settings and lets any be set by
 * hand. Saved vibes come back with one tap. Playing goes through the same
 * timing as the picker: now, after this track, or when the queue clears.
 */
import { Dialog } from "@base-ui/react/dialog"
import { ArrowCounterClockwiseIcon, CaretDownIcon, PlayIcon, XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { animate, useMotionValue, useReducedMotion } from "motion/react"
import { useEffect, useId, useLayoutEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from "react"
import { toast } from "sonner"
import { TrackThumb } from "@/components/queue/TrackThumb"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Slider } from "@/components/ui/slider"
import { Spinner } from "@/components/ui/spinner"
import { useDeleteVibe, usePreview, useSaveVibe, useStudio } from "@/hooks/use-vibe-studio"
import { useMediaQuery } from "@/hooks/use-media-query"
import { useIdentity } from "@/providers/identity"
import { useSettings } from "@/providers/settings"
import { FEELS, PROGRESSIONS, type Feel, type Preview, type SavedVibe, type StudioOptions, type VibeConfig } from "@/lib/api/vibe-studio"
import type { Theme } from "@/lib/theme/generate"
import {
  DISCOVERY_STEPS, FEEL_NAMES, PROGRESSION_LABELS, WHEEL, camelotNeighbours, configKey, curvePath, feelLabel, harmonicLabel, labelAt,
  linePath, sector, setFeel, suggestName, tempoSpan, toggle, varietyLabel,
} from "./studio"
import { studioArt } from "./studio-art"
import {
  GROUP_LABELS, TERMS, describeConfig, readIntent, retune, toggleTerm, toggleWord, tuningFor, withTuning, type IntentGroup, type Tuning,
} from "./studio-intent"
import { StudioMatrix } from "./StudioMatrix"
import { themeForLook } from "./theme"
import { VibePalette } from "./VibePalette"
import type { VibeTiming } from "./VibePicker"

interface VibeStudioProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  timing: VibeTiming
  blocked: string | null
  busy: boolean
  /** Resolves true once the vibe is playing or queued to; the studio then closes. */
  onPlay: (config: VibeConfig, name: string) => Promise<boolean>
}

const START: Record<VibeTiming, string> = { now: "Start", "after-track": "Play after this track", "when-clear": "Play when the queue clears" }
const GROUPS: IntentGroup[] = ["energy", "mood", "sound", "movement", "mix"]
const GENRE_CHIPS = 10

export function VibeStudio({ open, onOpenChange, timing, blocked, busy, onPlay }: VibeStudioProps) {
  const { room } = useTerms()
  const title = useRef<HTMLHeadingElement>(null)
  const closeIcon = useRef<SVGSVGElement>(null)
  const describe = useRef<HTMLTextAreaElement>(null)
  const studio = useStudio(open)
  const { withName } = useIdentity()
  const { settings } = useSettings()
  const still = !!useReducedMotion()
  const [words, setWords] = useState("")
  const [tuning, setTuning] = useState<Tuning>({})
  const [name, setName] = useState("")
  const [savedId, setSavedId] = useState<string | null>(null)
  const [tuneOpen, setTuneOpen] = useState(false)
  const options = studio.data?.options
  const saved = studio.data?.saved ?? []

  const reading = useMemo(() => readIntent(words, options ?? NO_OPTIONS), [words, options])
  const config = useMemo<VibeConfig>(() => {
    const tuned = withTuning(reading.config, tuning)
    const trimmed = words.trim()
    return trimmed ? { ...tuned, words: trimmed } : tuned
  }, [reading, tuning, words])
  const preview = usePreview(config, open && !!studio.data)
  const save = useSaveVibe()
  const remove = useDeleteVibe()
  const suggested = describeConfig(config) || suggestName(config)
  const loaded = saved.find((v) => v.id === savedId)
  const changed = !loaded || loaded.name !== (name.trim() || suggested) || configKey(loaded.config) !== configKey(config)
  const art = useMemo(() => studioArt(config, options), [config, options])

  // The room takes the panel's colours, crossfading as they change, like the picker.
  const themes = useRoomThemes(settings.artworkColours ? art.palette : null)
  const pointer = useRef<{ x: number; y: number } | null>(null)
  // With a mouse, typing is the first thing to do; on a phone that would only throw up the keyboard.
  const fine = useMediaQuery("(pointer: fine)")
  const ready = !!options
  useEffect(() => {
    if (open && ready && fine) describe.current?.focus()
  }, [open, ready, fine])

  // Spotify searches require the same name as the main search box. The
  // studio closes while the join dialog is open and comes back with every
  // setting kept.
  const withDiscovery = (discovery: number, apply: () => void) => {
    if (!discovery || !options?.discovery.spotify) {
      apply()
      return
    }
    if (!withName(() => {
      apply()
      onOpenChange(true)
    })) onOpenChange(false)
  }
  const onWords = (next: string) => {
    if (!options) {
      setWords(next)
      return
    }
    const before = readIntent(words, options).config
    const after = readIntent(next, options).config
    const apply = () => {
      setTuning((t) => retune(t, before, after))
      setWords(next)
    }
    // Words that turn discovery on ("something new") ask for a name as the dial does.
    if (after.discovery > 0 && before.discovery === 0) withDiscovery(after.discovery, apply)
    else apply()
  }
  // Fine tune hands over whole values; a feel left out is cleared, so the words can't bring it back.
  const update = (patch: Partial<Omit<VibeConfig, "version" | "words">>) => setTuning((t) => {
    const { feel, ...rest } = patch
    const next: Tuning = { ...t, ...rest }
    if ("feel" in patch) next.feel = Object.fromEntries(FEELS.map((f) => [f, feel?.[f] ?? null]))
    return next
  })
  const load = (vibe: SavedVibe) => {
    const text = vibe.config.words ?? ""
    setWords(text)
    setTuning(tuningFor(vibe.config, readIntent(text, options ?? NO_OPTIONS).config))
    setName(vibe.name)
    setSavedId(vibe.id)
  }
  const reset = () => { setWords(""); setTuning({}); setName(""); setSavedId(null); describe.current?.focus() }
  const pristine = !words && !name && Object.keys(tuning).length === 0

  const onSave = () => withName(() => save.mutate({ config, name: name.trim() || suggested, id: savedId ?? undefined }, {
    onSuccess: ({ id }) => { setSavedId(id); if (!name.trim()) setName(suggested) },
    onError: (error) => toast(error.message),
  }))
  const onDelete = (vibe: SavedVibe) => {
    if (vibe.id === savedId) setSavedId(null)
    remove.mutate(vibe.id, { onError: (error) => toast(error.message) })
  }
  const empty = preview.data?.eligible === 0

  // Genre chips edit the words, unless genres were set by hand in Fine tune.
  const toggleGenre = (genre: string) => {
    if ("genres" in tuning) update({ genres: toggle(config.genres, genre) })
    else onWords(toggleWord(words, genre, !config.genres?.includes(genre)))
  }
  const genreChips = useMemo(() => {
    if (!options) return []
    const top = options.genres.slice(0, GENRE_CHIPS)
    const chosen = options.genres.filter((g) => config.genres?.includes(g.name) && !top.includes(g))
    return [...top, ...chosen]
  }, [options, config.genres])

  return (
    <Dialog.Root open={open} onOpenChange={onOpenChange}>
      <Dialog.Portal>
        <Dialog.Backdrop className="fixed inset-0 z-50 bg-black/30 backdrop-blur-[28px] backdrop-saturate-150 transition-opacity duration-300 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none" />
        <Dialog.Popup data-vibe-studio
          className="fixed inset-0 z-50 overflow-clip text-foreground outline-none transition-opacity duration-300 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none">
          {themes && <VibePalette progress={themes.progress} themes={themes.list} title={title} close={closeIcon} />}
          <div className="relative flex h-full flex-col">
            <header className="flex shrink-0 items-center gap-2 px-6 pt-[max(1rem,env(safe-area-inset-top))] pb-2 sm:px-10">
              <Dialog.Title ref={title} className="mr-auto font-heading text-2xl">Vibe Studio</Dialog.Title>
              <Button variant="glass" size="lg" className="h-10" onClick={reset} disabled={pristine}>
                <ArrowCounterClockwiseIcon data-icon="inline-start" aria-hidden="true" />Reset
              </Button>
              <Dialog.Close render={<Button variant="glass" size="icon-lg" className="-mr-2 sm:-mr-2" />}>
                <XIcon ref={closeIcon} aria-hidden="true" />
                <span className="sr-only">Close</span>
              </Dialog.Close>
            </header>

            {!options ? (
              <div className="grid flex-1 place-items-center text-sm text-muted-foreground">
                {studio.isError ? "Couldn’t load the studio." : <Spinner className="size-6" />}
              </div>
            ) : (
              <div className="grid min-h-0 flex-1 auto-rows-max content-start overflow-y-auto [overflow-anchor:none] md:grid-cols-[minmax(0,1.1fr)_minmax(0,1fr)] md:auto-rows-auto md:content-stretch md:overflow-hidden">
                <div className="order-2 grid min-w-0 content-start gap-8 px-6 pt-2 pb-10 sm:px-10 md:order-none md:overflow-y-auto md:pt-6">
                  {saved.length > 0 && (
                    <div role="group" aria-label="Saved" className="flex flex-wrap gap-2">
                      {saved.map((vibe) => (
                        <span key={vibe.id} className={cn("inline-flex h-9 items-center rounded-full bg-foreground/8 transition-colors duration-150",
                          vibe.id === savedId && "bg-foreground text-background")}>
                          <button type="button" onClick={() => load(vibe)} aria-pressed={vibe.id === savedId}
                            className="h-full rounded-full pr-2 pl-4 text-sm outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">{vibe.name}</button>
                          <button type="button" onClick={() => onDelete(vibe)} aria-label={`Delete ${vibe.name}`}
                            className="mr-1 grid size-7 place-items-center rounded-full opacity-60 outline-none transition-opacity duration-150 hover:opacity-100 focus-visible:opacity-100 focus-visible:ring-[3px] focus-visible:ring-ring/50">
                            <XIcon className="size-3.5" aria-hidden="true" />
                          </button>
                        </span>
                      ))}
                    </div>
                  )}

                  <textarea ref={describe} data-no-scrollbar value={words} onChange={(e) => onWords(e.target.value)} rows={2} maxLength={240} spellCheck={false}
                    aria-label="Describe the vibe" placeholder="Groovy, fairly chilled, jazzy, with a bit of movement"
                    className="field-sizing-content min-h-[2lh] w-full resize-none overflow-hidden bg-transparent pb-1 font-heading text-3xl leading-tight tracking-[-0.02em] text-foreground outline-none placeholder:text-foreground/30 sm:text-4xl" />

                  <div className="grid gap-4">
                    {GROUPS.map((group) => {
                      const terms = TERMS.filter((t) => t.group === group && (!t.needsDiscovery || options.discovery.available))
                      return (
                        <TermRow key={group} label={GROUP_LABELS[group]}>
                          {terms.map((term) => {
                            const on = reading.terms.has(term.id)
                            return (
                              <button key={term.id} type="button" aria-pressed={on} className={chip}
                                onClick={() => onWords(toggleTerm(words, term, !on))}>{term.label}</button>
                            )
                          })}
                        </TermRow>
                      )
                    })}
                    {genreChips.length > 0 && (
                      <TermRow label="Genre">
                        {genreChips.map((g) => (
                          <button key={g.name} type="button" aria-pressed={!!config.genres?.includes(g.name)} className={chip}
                            onClick={() => toggleGenre(g.name)}>{g.name}</button>
                        ))}
                      </TermRow>
                    )}
                  </div>

                  <section className="grid gap-6">
                    <button type="button" aria-expanded={tuneOpen} onClick={() => setTuneOpen(!tuneOpen)}
                      className="group/tune -mx-2 flex items-center gap-2 justify-self-start rounded-full px-2 py-1 font-heading text-xl tracking-tight outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
                      Fine tune
                      <CaretDownIcon aria-hidden="true" className="size-4 text-muted-foreground transition-transform duration-200 ease-out group-aria-expanded/tune:rotate-180 motion-reduce:transition-none" />
                    </button>
                    {tuneOpen && (
                      <div className="grid gap-7">
                        <FeelField options={options} config={config} update={update} />
                        <ChipField label="Genres" items={options.genres} selected={config.genres} onToggle={(g) => update({ genres: toggle(config.genres, g) })} />
                        {options.moods.length > 0 && (
                          <ChipField label="Tags" items={options.moods} selected={config.moods} onToggle={(m) => update({ moods: toggle(config.moods, m) })} capitalise />
                        )}
                        <TempoField options={options} config={config} update={update} />
                        <KeyField options={options} config={config} update={update} />
                        <ShapeField options={options} config={config} update={update} />
                        {(options.discovery.available || config.discovery > 0) && (
                          <Field label="Discovery">
                            <div role="radiogroup" aria-label="Discovery" className="grid grid-cols-2 gap-1 rounded-2xl bg-foreground/6 p-1 xl:grid-cols-5">
                              {DISCOVERY_STEPS.map((step) => (
                                <button key={step.value} type="button" role="radio" disabled={!options.discovery.available && step.value > 0} aria-checked={config.discovery === step.value}
                                  onClick={() => withDiscovery(step.value, () => update({ discovery: step.value }))}
                                  className="h-9 truncate rounded-full px-2 text-xs outline-none transition-colors duration-150 hover:bg-foreground/8 focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-checked:bg-foreground aria-checked:text-background">
                                  {step.label}
                                </button>
                              ))}
                            </div>
                            <div role="status" className="text-sm text-muted-foreground">
                              {!options.discovery.available ? "Discovery is offline. Choose Library or switch on a music account." :
                                config.discovery > 0 && preview.pending ? `Looking for tracks the ${room} hasn’t played…` :
                                config.discovery > 0 && (preview.isError || preview.data?.spotifyFailed) ? (
                                  <>{preview.isError ? "Preview unavailable." : "Spotify couldn’t finish searching."}{" "}
                                    <button type="button" className="underline underline-offset-2" onClick={() => void preview.refetch()}>Try again</button>
                                  </>
                                ) : config.discovery === 1 && empty ? "No unheard tracks found. Try another genre or choose Mostly new." :
                                options.discovery.spotify ? `Spotify searches by genre. New tracks are outside the library and the ${room}’s play history.` :
                                `New tracks come from TIDAL recommendations and exclude past ${room} plays.`}
                            </div>
                          </Field>
                        )}
                        <Field label="Variety" value={varietyLabel(config.variety)}>
                          <Slider aria-label="Variety" min={0} max={1} step={0.05} value={[config.variety]} onValueChange={(v) => update({ variety: first(v) })} />
                        </Field>
                      </div>
                    )}
                  </section>
                </div>

                <div className="contents md:flex md:min-w-0 md:flex-col md:overflow-y-auto">
                  <div className="order-1 relative mx-0 h-[clamp(8rem,24vh,13rem)] shrink-0 md:mx-0 md:mt-4 md:h-[clamp(11rem,34vh,17rem)]"
                    onPointerMove={(e: PointerEvent<HTMLDivElement>) => {
                      const box = e.currentTarget.getBoundingClientRect()
                      pointer.current = { x: (e.clientX - box.left) / box.width, y: (e.clientY - box.top) / box.height }
                    }}
                    onPointerLeave={() => { pointer.current = null }}>
                    <StudioMatrix art={art} pointer={pointer} still={still} clear className="studio-panel absolute inset-0 size-full" />
                  </div>
                  <aside aria-label="Preview" className="order-3 min-w-0 px-6 pt-2 sm:px-10">
                    <SessionPreview preview={preview.data} pending={preview.pending} failed={preview.isError} />
                    {options.attribution.tidal && (
                      <p className="pb-6 text-xs text-muted-foreground">
                        Track data from <a href="https://tidal.com" target="_blank" rel="noreferrer" className="underline underline-offset-2 hover:text-foreground">TIDAL</a>
                      </p>
                    )}
                  </aside>
                </div>
              </div>
            )}
            {options && (
              <footer className="flex shrink-0 flex-wrap items-center justify-end gap-2 px-6 pt-3 pb-[max(1rem,env(safe-area-inset-bottom))] sm:px-10">
                <Input aria-label="Name" value={name} placeholder={suggested} maxLength={60} onChange={(e) => setName(e.target.value)}
                  className="h-11 min-w-40 flex-1 rounded-full border-foreground/10 bg-foreground/6 px-5 md:max-w-xs" />
                <Button variant="glass" size="lg" className="h-11" onClick={onSave} disabled={save.isPending || !changed}>
                  {save.isPending && <Spinner data-icon="inline-start" />}{loaded && !changed ? "Saved" : "Save"}
                </Button>
                <Button size="xl" className="h-11" disabled={busy || Boolean(blocked) || empty || (config.discovery > 0 && preview.pending)}
                  onClick={() => { void onPlay(config, name.trim() || suggested).then((done) => { if (done) onOpenChange(false) }) }}>
                  {busy ? <Spinner data-icon="inline-start" /> : <PlayIcon weight="fill" data-icon="inline-start" aria-hidden="true" />}{START[timing]}
                </Button>
                {blocked && <p className="w-full text-right text-sm text-muted-foreground">{blocked}</p>}
              </footer>
            )}
          </div>
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

const NO_OPTIONS: Pick<StudioOptions, "genres" | "moods" | "discovery"> = { genres: [], moods: [], discovery: { available: false } }

/**
 * The room's themes for a palette: the one before and the one now, with a
 * position that runs from one to the other when the palette changes.
 */
function useRoomThemes(palette: ReturnType<typeof studioArt>["palette"] | null) {
  const progress = useMotionValue(1)
  const still = !!useReducedMotion()
  const theme = useMemo(() => (palette ? themeForLook({ pattern: "wave", palette, seed: 0, bpm: 120 }) : null), [palette])
  const [pair, setPair] = useState<[Theme | null, Theme | null]>([theme, theme])
  // A new palette: remember the one it leaves, during render, so both paint together.
  if (pair[1] !== theme) setPair([still || !pair[1] ? theme : pair[1], theme])
  useLayoutEffect(() => {
    progress.jump(0)
    const run = animate(progress, 1, { duration: still ? 0 : 0.6, ease: [0.22, 1, 0.36, 1] })
    return () => run.stop()
  }, [theme, progress, still])
  const [from, to] = pair
  return from && to ? { list: [from, to], progress } : null
}

const first = (v: number | readonly number[]) => (typeof v === "number" ? v : v[0])

function TermRow({ label, children }: { label: string; children: ReactNode }) {
  const id = useId()
  return (
    <div role="group" aria-labelledby={id} className="grid gap-x-4 gap-y-2 sm:grid-cols-[5.5rem_minmax(0,1fr)] sm:items-baseline">
      <span id={id} className="text-sm text-muted-foreground">{label}</span>
      <div className="flex flex-wrap gap-2">{children}</div>
    </div>
  )
}

function Field({ label, value, children, action }: { label: string; value?: ReactNode; action?: ReactNode; children: ReactNode }) {
  const id = useId()
  return (
    <section aria-labelledby={id} className="grid gap-3 border-b border-foreground/10 pb-6 last:border-b-0">
      <div className="flex items-baseline gap-3">
        <h3 id={id} className="text-base font-medium">{label}</h3>
        {value !== undefined && <span className="text-xs text-muted-foreground tabular-nums">{value}</span>}
        <span className="flex-1" />
        {action}
      </div>
      {children}
    </section>
  )
}

const chip = "h-9 rounded-full bg-foreground/8 px-4 text-sm outline-none transition-[background-color,color,scale] duration-150 ease-out hover:bg-foreground/14 focus-visible:ring-[3px] focus-visible:ring-ring/50 active:scale-[0.97] aria-pressed:bg-foreground aria-pressed:text-background"

function ChipField({ label, items, selected, onToggle, capitalise }: {
  label: string; items: { name: string; count: number }[]; selected?: string[]; onToggle: (name: string) => void; capitalise?: boolean
}) {
  const [all, setAll] = useState(false)
  const LIMIT = 14
  // Chosen ones always show, even past the limit.
  const shown = all ? items : items.filter((item, i) => i < LIMIT || selected?.includes(item.name))
  return (
    <Field label={label} value={selected?.length ? undefined : "Any"}
      action={items.length > LIMIT && <button type="button" onClick={() => setAll(!all)} className="text-sm text-muted-foreground outline-none hover:text-foreground focus-visible:underline">{all ? "Fewer" : "All"}</button>}>
      {items.length === 0 ? <p className="text-sm text-muted-foreground">None tagged yet</p> : (
        <div className="flex flex-wrap gap-2">
          {shown.map((item) => (
            <button key={item.name} type="button" aria-pressed={!!selected?.includes(item.name)} onClick={() => onToggle(item.name)}
              className={cn(chip, capitalise && "capitalize")}>
              {item.name}
            </button>
          ))}
        </div>
      )}
    </Field>
  )
}

interface FieldProps { options: StudioOptions; config: VibeConfig; update: (patch: Partial<Omit<VibeConfig, "version" | "words">>) => void }

const TEMPO_MIN = 60
const TEMPO_MAX = 200

function TempoField({ options, config, update }: FieldProps) {
  const tempo = config.tempo
  const { histogram, from, step } = options.tempo
  const top = Math.max(1, ...histogram)
  const W = 320
  const H = 44
  const x = (bpm: number) => ((bpm - TEMPO_MIN) / (TEMPO_MAX - TEMPO_MIN)) * W
  const band = tempo ? [tempo.target * (1 - tempo.tolerance / 100), tempo.target * (1 + tempo.tolerance / 100)] : null
  if (options.tempo.coverage === 0 && !tempo) {
    return <Field label="Tempo" value="Any"><p className="text-sm text-muted-foreground">No tempo data yet</p></Field>
  }
  return (
    <Field label="Tempo" value={tempo ? `${Math.round(tempo.target)} BPM` : "Any"}
      action={tempo && <button type="button" onClick={() => update({ tempo: undefined })} className="text-sm text-muted-foreground outline-none hover:text-foreground focus-visible:underline">Clear</button>}>
      <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true" className="block h-11 w-full">
        {band && <rect x={x(band[0])} width={Math.max(2, x(band[1]) - x(band[0]))} y={0} height={H} rx={3} className="fill-foreground/10" />}
        {histogram.map((n, i) => {
          const bpm = from + i * step
          const h = n ? Math.max(2, (n / top) * (H - 2)) : 0
          const lit = band ? bpm + step > band[0] && bpm < band[1] : true
          return <rect key={i} x={x(bpm) + 0.5} width={Math.max(1, x(bpm + step) - x(bpm) - 1)} y={H - h} height={h} rx={1}
            className={lit ? "fill-foreground/55" : "fill-foreground/15"} />
        })}
      </svg>
      <Slider aria-label="Tempo" min={TEMPO_MIN} max={TEMPO_MAX} step={1} value={[tempo?.target ?? 120]}
        className={cn(!tempo && "opacity-50 transition-opacity hover:opacity-100")}
        onValueChange={(v) => update({ tempo: { target: first(v), tolerance: tempo?.tolerance ?? 6, ...(tempo?.halfTime ? { halfTime: true } : {}) } })} />
      {tempo && (
        <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-4 pt-1">
          <span className="text-sm text-muted-foreground">Range</span>
          <Slider aria-label="Tempo range" min={2} max={25} step={1} value={[tempo.tolerance]}
            onValueChange={(v) => update({ tempo: { ...tempo, tolerance: first(v) } })} />
          <span className="w-12 text-right text-sm tabular-nums">±{Math.round(tempo.tolerance)}%</span>
          <span className="text-sm text-muted-foreground">Half time</span>
          <button type="button" aria-pressed={!!tempo.halfTime} onClick={() => update({ tempo: { ...tempo, halfTime: !tempo.halfTime || undefined } })}
            className={cn(chip, "h-8 justify-self-start px-3")}>{tempo.halfTime ? "Allowed" : "Off"}</button>
        </div>
      )}
    </Field>
  )
}

function FeelField({ options, config, update }: FieldProps) {
  const feel = config.feel ?? {}
  const chosen = Object.keys(feel).length > 0
  if (options.feel.coverage === 0 && !chosen) {
    return <Field label="Feel" value="Any"><p className="text-sm text-muted-foreground">No sound data yet</p></Field>
  }
  return (
    <Field label="Feel" value={chosen ? undefined : "Any"}
      action={chosen && <button type="button" onClick={() => update({ feel: undefined })} className="text-sm text-muted-foreground outline-none hover:text-foreground focus-visible:underline">Clear</button>}>
      <div className="grid grid-cols-2 gap-x-3 gap-y-4 sm:gap-x-4">
        {FEELS.map((name) => <FeelRow key={name} name={name} value={feel[name]} histogram={options.feel.histograms[name]}
          onChange={(v) => update({ feel: setFeel(config.feel, name, v) })} />)}
      </div>
    </Field>
  )
}

function FeelRow({ name, value, histogram, onChange }: { name: Feel; value?: number; histogram: number[]; onChange: (v: number | undefined) => void }) {
  const top = Math.max(1, ...histogram)
  const W = 320
  const H = 20
  const set = value !== undefined
  return (
    <div className="grid min-w-0 grid-cols-[minmax(0,1fr)_auto] items-baseline gap-x-2 gap-y-1 rounded-xl bg-foreground/5 px-3 pt-2.5 pb-1.5 sm:px-4">
      <span className="col-span-2 text-sm font-medium xl:col-span-1">{FEEL_NAMES[name]}</span>
      <div className="col-span-2 row-start-3 grid gap-1 xl:row-start-2">
        <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" aria-hidden="true" className="block h-5 w-full">
          {histogram.map((n, i) => {
            const h = n ? Math.max(1.5, (n / top) * H) : 0
            const lit = !set || Math.abs((i + 0.5) / histogram.length - value) <= 0.2
            return <rect key={i} x={(i / histogram.length) * W + 1} width={W / histogram.length - 2} y={H - h} height={h} rx={1}
              className={lit ? "fill-primary/50" : "fill-foreground/12"} />
          })}
        </svg>
        <Slider aria-label={FEEL_NAMES[name]} min={0} max={1} step={0.05} value={[value ?? 0.5]}
          className={cn(!set && "opacity-50 transition-opacity hover:opacity-100")} onValueChange={(v) => onChange(first(v))} />
      </div>
      {set ? (
        <button type="button" onClick={() => onChange(undefined)} aria-label={`${FEEL_NAMES[name]}: ${feelLabel(name, value)}. Set to any`}
          className="col-span-2 justify-self-start text-left text-xs text-muted-foreground outline-none hover:text-foreground focus-visible:underline xl:col-span-1 xl:justify-self-end xl:text-right">{feelLabel(name, value)}</button>
      ) : <span className="col-span-2 text-xs text-muted-foreground xl:col-span-1 xl:justify-self-end">Any</span>}
    </div>
  )
}

function KeyField({ options, config, update }: FieldProps) {
  const counts = options.keys.counts
  const top = Math.max(1, ...Object.values(counts))
  const near = useMemo(() => new Set(config.key ? camelotNeighbours(config.key) : []), [config.key])
  const C = 110
  const pick = (code: string) => update({ key: config.key === code ? undefined : code })
  return (
    <Field label="Key mixing" value={harmonicLabel(config.harmonic)}>
      <Slider aria-label="Key mixing" min={0} max={1} step={0.05} value={[config.harmonic]} onValueChange={(v) => update({ harmonic: first(v) })} />
      {options.keys.coverage > 0 && (
        <div className="flex flex-wrap items-center gap-6 pt-2">
          <svg viewBox={`0 0 ${C * 2} ${C * 2}`} role="group" aria-label="Starting key" className="size-52 shrink-0 select-none">
            {WHEEL.map((slot) => {
              // 12 sits at the top, as on a DJ's wheel.
              const i = slot.number % 12
              const a0 = (i - 0.5) / 12 + 0.002
              const a1 = (i + 0.5) / 12 - 0.002
              return (["B", "A"] as const).map((letter) => {
                const code = `${slot.number}${letter}`
                const outer = letter === "B"
                const n = counts[code] ?? 0
                const chosen = config.key === code
                const [lx, ly] = labelAt(C, C, outer ? 88 : 56, i / 12)
                return (
                  <g key={code}>
                    <path d={sector(C, C, outer ? 72 : 40, outer ? 106 : 70, a0, a1)} role="button" tabIndex={0}
                      aria-pressed={chosen} aria-label={`${outer ? slot.major : slot.minor} (${code}), ${n} tracks`}
                      onClick={() => pick(code)} onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); pick(code) } }}
                      className={cn("cursor-pointer outline-none transition-[fill-opacity] duration-150 focus-visible:stroke-ring focus-visible:stroke-2",
                        chosen ? "fill-primary" : near.has(code) ? "fill-primary/45" : "fill-foreground")}
                      fillOpacity={chosen || near.has(code) ? 1 : 0.06 + 0.5 * (n / top)} />
                    <text x={lx} y={ly} textAnchor="middle" dominantBaseline="central"
                      className={cn("pointer-events-none text-[9px] tabular-nums", chosen ? "fill-primary-foreground" : "fill-foreground/80")}>{code}</text>
                  </g>
                )
              })
            })}
            <text x={C} y={C} textAnchor="middle" dominantBaseline="central" className="pointer-events-none fill-foreground font-heading text-[15px]">
              {config.key ? keyName(config.key) : "Any"}
            </text>
          </svg>
        </div>
      )}
    </Field>
  )
}

function keyName(code: string): string {
  const match = /^(\d{1,2})([AB])$/.exec(code)
  const slot = match && WHEEL.find((s) => s.number === Number(match[1]))
  return slot ? (match[2] === "B" ? slot.major : slot.minor) : code
}

function ShapeField({ options, config, update }: FieldProps) {
  const kind = config.progression.kind
  const timed = kind === "build" || kind === "windDown"
  const minutes = config.progression.minutes ?? 60
  return (
    <Field label="Shape" value={timed ? `Over ${minutes} min` : undefined}>
      <div role="radiogroup" aria-label="Shape" className="grid grid-cols-4 gap-2">
        {PROGRESSIONS.map((p) => (
          <button key={p} type="button" role="radio" aria-checked={kind === p}
            onClick={() => update({ progression: { kind: p, ...(p === "build" || p === "windDown" ? { minutes } : {}) } })}
            className="group/shape grid gap-2 rounded-2xl bg-foreground/6 p-3 text-left outline-none transition-[background-color,scale] duration-150 ease-out hover:bg-foreground/10 focus-visible:ring-[3px] focus-visible:ring-ring/50 active:scale-[0.97] aria-checked:bg-foreground aria-checked:text-background">
            <svg viewBox="0 0 80 32" aria-hidden="true" className="block h-8 w-full">
              <path d={curvePath(options.curves[p], 80, 32)} fill="none" strokeWidth={2} strokeLinecap="round" strokeLinejoin="round" className="stroke-current" />
            </svg>
            <span className="truncate text-xs">{PROGRESSION_LABELS[p]}</span>
          </button>
        ))}
      </div>
      {timed && (
        <Slider aria-label="Shape length in minutes" min={15} max={180} step={15} value={[minutes]}
          onValueChange={(v) => update({ progression: { kind, minutes: first(v) } })} />
      )}
    </Field>
  )
}

function SessionPreview({ preview, pending, failed }: { preview: Preview | undefined; pending: boolean; failed: boolean }) {
  // The last preview stays up while the next loads (keepPreviousData); it dims at once so a change shows on the next paint.
  const shown = preview
  if (!shown) {
    return <div className="grid h-32 place-items-center text-sm text-muted-foreground">{failed ? "Couldn’t preview this vibe." : <Spinner className="size-5" />}</div>
  }
  const W = 480
  const H = 120
  const [lo, hi] = tempoSpan(shown)
  const tempos = shown.sample.map((t) => t.tempo)
  const targets = shown.sample.map((t) => t.targetTempo)
  const hasTempo = tempos.some((t) => t !== undefined)
  const energies = shown.sample.map((t) => t.energy)
  const energyTargets = shown.sample.map((t) => t.targetEnergy)
  const hasEnergy = energies.some((e) => e !== undefined)
  return (
    <div aria-busy={pending} className={cn("transition-opacity duration-200 ease-out motion-reduce:transition-none", pending && "opacity-55")}>
      <div className="flex flex-wrap items-baseline justify-between gap-2 border-b border-foreground/10 pb-3">
        <h2 className="font-heading text-2xl tracking-tight">Session preview</h2>
        <p className="text-sm text-muted-foreground tabular-nums">{shown.eligible} {shown.eligible === 1 ? "track" : "tracks"}</p>
      </div>
      {shown.eligible === 0 ? (
        <p className="mt-6 text-sm text-muted-foreground">Nothing fits. Loosen a dial.</p>
      ) : (
        <>
          {hasTempo && (
            <figure className="mt-6">
              <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" role="img" aria-label={`Tempo across the session, ${lo} to ${hi} BPM`} className="block h-20 w-full overflow-visible">
                <path d={linePath(targets, W, H, lo, hi)} fill="none" strokeWidth={1.5} strokeDasharray="4 5" vectorEffect="non-scaling-stroke" className="stroke-foreground/30" />
                <path d={linePath(tempos, W, H, lo, hi)} fill="none" strokeWidth={2.5} strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" className="stroke-primary" />
              </svg>
              <figcaption className="mt-1 flex justify-between text-xs text-muted-foreground tabular-nums">
                <span>{lo}–{hi} BPM</span><span>{Math.round(shown.sample.at(-1)?.at ?? 0)} min</span>
              </figcaption>
            </figure>
          )}
          {hasEnergy && (
            <figure className="mt-4">
              <svg viewBox={`0 0 ${W} 64`} preserveAspectRatio="none" role="img" aria-label="Energy across the session" className="block h-14 w-full overflow-visible">
                <path d={linePath(energyTargets, W, 64, 0, 1)} fill="none" strokeWidth={1.5} strokeDasharray="4 5" vectorEffect="non-scaling-stroke" className="stroke-foreground/30" />
                <path d={linePath(energies, W, 64, 0, 1)} fill="none" strokeWidth={2.5} strokeLinecap="round" strokeLinejoin="round" vectorEffect="non-scaling-stroke" className="stroke-foreground/70" />
              </svg>
              <figcaption className="mt-1 text-xs text-muted-foreground">Energy</figcaption>
            </figure>
          )}
          <ol className="mt-6 grid gap-1 pb-4">
            {shown.sample.map((track) => (
              <li key={track.key} className="flex min-w-0 items-center gap-3 rounded-xl py-1.5">
                <TrackThumb title={track.title} art={track.art} className="size-10" />
                <span className="min-w-0 flex-1">
                  <span className="block truncate text-sm">{track.title}</span>
                  <span className="block truncate text-xs text-muted-foreground">{track.artist}</span>
                </span>
                {!track.familiar && <span className="rounded-full bg-primary/15 px-2 py-0.5 text-xs text-primary">New</span>}
                {track.tempo && <span className="text-xs text-muted-foreground tabular-nums">{Math.round(track.tempo)}</span>}
                {track.camelot && <span title={track.musicalKey} className="w-9 rounded-full bg-foreground/8 py-0.5 text-center text-xs tabular-nums">{track.camelot}</span>}
              </li>
            ))}
          </ol>
        </>
      )}
    </div>
  )
}
