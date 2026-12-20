/**
 * Development only (http://localhost:5173/design-system): the owned shadcn
 * components in Fair Play's variants, lit by representative artwork palettes,
 * including the extremes, with the live contrast report for each.
 * Not shipped: main.tsx only imports this when import.meta.env.DEV.
 */
import { DotsThreeIcon, PauseIcon, PlayIcon, PlusIcon, SkipForwardIcon, SpeakerHighIcon } from "@phosphor-icons/react"
import { useEffect, useMemo, useState } from "react"
import { toast } from "sonner"
import { AmbientBackground } from "@/components/player/AmbientBackground"
import { ServiceIcon } from "@/components/brand/service-icon"
import { TrackThumb } from "@/components/queue/TrackThumb"
import { Badge } from "@/components/ui/badge"
import { Button } from "@/components/ui/button"
import { Checkbox } from "@/components/ui/checkbox"
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle, DialogTrigger } from "@/components/ui/dialog"
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu"
import { Input } from "@/components/ui/input"
import { Popover, PopoverContent, PopoverTrigger } from "@/components/ui/popover"
import { Skeleton } from "@/components/ui/skeleton"
import { Slider } from "@/components/ui/slider"
import { Spinner } from "@/components/ui/spinner"
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group"
import { paletteFromPixels } from "@/lib/palette/extract"
import { parseOklch, type Oklch } from "@/lib/theme/color"
import { themeController } from "@/lib/theme/controller"
import { REST_THEME, contrastReport, generateTheme, type Theme } from "@/lib/theme/generate"
import { COVERS } from "@/test/covers"

const PALETTES: { id: string; label: string; pixels: Uint8ClampedArray | null }[] = [
  { id: "warmOrange", label: "Warm orange", pixels: COVERS.warmOrange },
  { id: "coolBlue", label: "Cool blue", pixels: COVERS.coolBlue },
  { id: "monochrome", label: "Monochrome", pixels: COVERS.monochrome },
  { id: "nearWhite", label: "Bright, near white", pixels: COVERS.nearWhite },
  { id: "neon", label: "Neon (extreme)", pixels: COVERS.neon },
  { id: "black", label: "Almost black", pixels: COVERS.black },
  { id: "rest", label: "No artwork (rest)", pixels: null },
]

const parse = (value: string): Oklch => parseOklch(value) ?? { l: 0, c: 0, h: 0 }

function themeFor(id: string): Theme {
  const entry = PALETTES.find((p) => p.id === id)
  const palette = entry?.pixels ? paletteFromPixels(entry.pixels) : null
  return palette ? generateTheme(`showcase:${id}`, palette) : REST_THEME
}

export default function Showcase() {
  const [id, setId] = useState("warmOrange")
  const theme = useMemo(() => themeFor(id), [id])
  useEffect(() => themeController.show(theme), [theme])
  const report = contrastReport(theme, parse)

  return (
    <>
      <AmbientBackground />
      <div className="relative z-[1] h-dvh overflow-y-auto">
        <div className="mx-auto grid max-w-6xl gap-10 px-6 py-10">
          <header className="grid gap-3">
            <p className="text-sm text-muted-foreground">Development only · preset b4VkwO8yw6</p>
            <h1 className="font-heading text-4xl">Fair Play design system</h1>
            <p className="max-w-2xl text-muted-foreground">Every surface below uses the preset’s semantic tokens. Pick a palette: the tokens are regenerated from that artwork and tween together with the room.</p>
            <ToggleGroup aria-label="Artwork palette" value={[id]} onValueChange={(next) => { if (next[0]) setId(next[0]) }} className="flex-wrap">
              {PALETTES.map((p) => <ToggleGroupItem key={p.id} value={p.id} variant="filter" size="sm">{p.label}</ToggleGroupItem>)}
            </ToggleGroup>
          </header>

          <section className="grid gap-4">
            <h2 className="font-heading text-2xl">Buttons</h2>
            <div className="flex flex-wrap items-center gap-3">
              <Button size="xl"><PlayIcon weight="fill" data-icon="inline-start" />Start the jukebox</Button>
              <Button size="icon-xl" aria-label="Pause"><PauseIcon weight="fill" /></Button>
              <Button variant="player" size="icon-lg" aria-label="Skip"><SkipForwardIcon weight="fill" /></Button>
              <Button variant="player" size="icon" aria-label="Add"><PlusIcon /></Button>
              <Button variant="glass" size="lg">Up next <span className="text-muted-foreground">8</span></Button>
              <Button>Default</Button>
              <Button variant="secondary">Secondary</Button>
              <Button variant="outline">Outline</Button>
              <Button variant="ghost">Ghost</Button>
              <Button variant="destructive">Destructive</Button>
              <Button variant="link">Link</Button>
              <Button disabled>Disabled</Button>
            </div>
          </section>

          <section className="grid gap-4 md:grid-cols-2">
            <div className="grid gap-4 rounded-4xl bg-card/70 p-6 text-card-foreground backdrop-blur-xl">
              <h2 className="font-heading text-2xl">Inputs and controls</h2>
              <Input placeholder="Song, artist or album" />
              <Input placeholder="Invalid field" aria-invalid />
              <div className="flex items-center gap-3"><SpeakerHighIcon className="size-5" /><Slider aria-label="Volume" defaultValue={[42]} className="flex-1" /></div>
              <label className="flex items-center gap-2 text-sm"><Checkbox defaultChecked />Select all</label>
              <ToggleGroup aria-label="Type" defaultValue={["all"]}>
                {["all", "Tracks", "Albums"].map((v) => <ToggleGroupItem key={v} value={v} variant="filter" size="sm">{v === "all" ? "Everything" : v}</ToggleGroupItem>)}
              </ToggleGroup>
              <div className="flex flex-wrap gap-2"><Badge>Playing</Badge><Badge variant="secondary">Queued</Badge><Badge variant="outline">Tidal</Badge><Badge variant="destructive">Failed</Badge></div>
            </div>
            <div className="grid content-start gap-4 rounded-4xl bg-sidebar/72 p-6 text-sidebar-foreground backdrop-blur-xl">
              <h2 className="font-heading text-2xl">Queue surface</h2>
              {["Night Ferry", "Paper Lanterns", "Concrete Garden"].map((title, i) => (
                <div key={title} data-mine={i === 1 || undefined} className="grid grid-cols-[1.5rem_3rem_minmax(0,1fr)] items-center gap-3 rounded-xl px-2 py-2 data-mine:bg-sidebar-accent/45">
                  <span className="text-center text-sm text-muted-foreground">{i + 1}</span>
                  <TrackThumb title={title} />
                  <div className="min-w-0"><p className="truncate text-sm font-medium">{title}</p><p className="flex items-center gap-1.5 text-xs text-muted-foreground"><ServiceIcon service="tidal" className="size-3.5" />The Halyards<span className="ml-auto">{i === 1 ? "You" : "Priya"}</span></p></div>
                </div>
              ))}
              <div className="rounded-xl border border-destructive/60 px-3 py-2"><p className="text-sm font-semibold">Velvet Signal</p><p className="text-sm text-destructive">Couldn’t play it. Trying the next request.</p></div>
              <p className="rounded-lg bg-warning/10 px-3 py-2 text-sm text-warning">Queue not refreshing.</p>
            </div>
          </section>

          <section className="grid gap-4">
            <h2 className="font-heading text-2xl">Overlays</h2>
            <div className="flex flex-wrap gap-3">
              <Dialog>
                <DialogTrigger render={<Button variant="glass" />}>Open dialog</DialogTrigger>
                <DialogContent className="bg-popover/95 backdrop-blur-xl">
                  <DialogHeader><DialogTitle className="font-heading text-2xl font-normal">Who’s choosing?</DialogTitle><DialogDescription>Your name sits beside your requests.</DialogDescription></DialogHeader>
                  <Input placeholder="e.g. Drew" />
                  <DialogFooter><Button variant="ghost">Cancel</Button><Button>Save</Button></DialogFooter>
                </DialogContent>
              </Dialog>
              <Popover>
                <PopoverTrigger render={<Button variant="glass" />}>Popover</PopoverTrigger>
                <PopoverContent>One turn each. First-time requesters go first.</PopoverContent>
              </Popover>
              <DropdownMenu>
                <DropdownMenuTrigger render={<Button variant="glass" size="icon" aria-label="More" />}><DotsThreeIcon /></DropdownMenuTrigger>
                <DropdownMenuContent>
                  <DropdownMenuItem>Add to queue</DropdownMenuItem>
                  <DropdownMenuItem>Open album</DropdownMenuItem>
                  <DropdownMenuSeparator />
                  <DropdownMenuItem variant="destructive">Remove</DropdownMenuItem>
                </DropdownMenuContent>
              </DropdownMenu>
              <Button variant="glass" onClick={() => toast("Added 3 tracks from “Office Fridays”, in order.")}>Toast</Button>
            </div>
            <div className="flex items-center gap-4 text-muted-foreground"><Spinner />Searching every source…<Skeleton className="h-10 w-48" /></div>
          </section>

          <section className="grid gap-4">
            <h2 className="font-heading text-2xl">Tokens and contrast</h2>
            <div className="grid grid-cols-2 gap-2 sm:grid-cols-4 lg:grid-cols-6">
              {Object.entries(theme.tokens).map(([name, value]) => (
                <div key={name} className="overflow-hidden rounded-xl border border-border text-xs">
                  <div className="h-10" style={{ background: value }} />
                  <p className="px-2 pt-1 font-medium">{name}</p>
                  <p className="truncate px-2 pb-2 text-muted-foreground">{value}</p>
                </div>
              ))}
            </div>
            <table className="w-full max-w-2xl text-left text-sm">
              <thead><tr className="text-muted-foreground"><th className="py-1 font-normal">Pair</th><th className="font-normal">Ratio</th><th className="font-normal">Target</th></tr></thead>
              <tbody>
                {report.map((row) => (
                  <tr key={row.pair} className="border-t border-border">
                    <td className="py-1">{row.pair}</td>
                    <td className={row.ratio >= row.target ? "" : "text-destructive"}>{row.ratio.toFixed(2)}:1</td>
                    <td className="text-muted-foreground">{row.target}:1</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </section>
        </div>
      </div>
    </>
  )
}
