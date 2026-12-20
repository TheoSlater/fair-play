/**
 * Development only (http://localhost:5173/track-record): a prototype of the
 * office's monthly recap. Office totals, top artists and the clock are real
 * (11 Nov – 7 Dec); anything a play log would record is made up. Covers load
 * from the library prototype server (prototypes/art on port 8792).
 * Not shipped: main.tsx only imports this when import.meta.env.DEV.
 */
import { PauseIcon, PlayIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { AnimatePresence, m, useReducedMotion } from "motion/react"
import { useCallback, useEffect, useState, type ReactNode } from "react"
import { ServiceIcon } from "@/components/brand/service-icon"
import { Art, Covers, Crate } from "@/components/library/parts"
import { Button } from "@/components/ui/button"
import { LedMatrix } from "@/components/vibes/LedMatrix"
import { lookFor, looksFor, type Look, type Palette, type Pattern } from "@/components/vibes/led"
import { DotBars, DotField, DotMeter, DotRing, DotText, DotVenn, Waffle, grow } from "@/components/stats/dots"

const art = (id: string) => `http://127.0.0.1:8792/art/${id}.jpg`

// The vibe cards' LED palettes.
const P = {
  ice: { ground: "#071019", ink: "#9FBEDC", dim: "#31486B" },
  rose: { ground: "#180707", ink: "#DC9E9E", dim: "#32506C" },
  moss: { ground: "#0B1807", ink: "#BADC9E", dim: "#366C32" },
  amber: { ground: "#170D04", ink: "#F2C46B", dim: "#6E4A1C" },
  violet: { ground: "#100819", ink: "#CDA9F5", dim: "#4B2E73" },
  teal: { ground: "#04130F", ink: "#8EE0C8", dim: "#1F5A4C" },
  coral: { ground: "#1A0906", ink: "#FF9E7A", dim: "#6B2E22" },
  chalk: { ground: "#0E0E10", ink: "#ECE6DA", dim: "#4A4740" },
  gold: { ground: "#141004", ink: "#F5DC7A", dim: "#5E5016" },
  cyan: { ground: "#03121A", ink: "#7FE6F2", dim: "#175463" },
  lime: { ground: "#0C1404", ink: "#D4F27A", dim: "#4A5E16" },
  magenta: { ground: "#170616", ink: "#F29EE0", dim: "#62245A" },
  sky: { ground: "#060C1A", ink: "#A6C4FF", dim: "#2A3F73" },
  peach: { ground: "#180D08", ink: "#FFC6A0", dim: "#6B4430" },
} satisfies Record<string, Palette>

const look = (pattern: Pattern, palette: Palette, seed = 7, bpm = 120): Look => ({ pattern, palette, seed, bpm })

// ── Card pieces ────────────────────────────────────────────────────────────

function Rise({ children, delay = 0, className }: { children: ReactNode; delay?: number; className?: string }) {
  const still = useReducedMotion()
  return (
    <m.div className={className} initial={{ opacity: 0, y: still ? 0 : 14 }} animate={{ opacity: 1, y: 0 }}
      transition={{ type: "spring", duration: 0.6, bounce: 0, delay }}>
      {children}
    </m.div>
  )
}

const Label = ({ children, className }: { children: ReactNode; className?: string }) =>
  <p className={cn("text-sm text-white/60", className)}>{children}</p>

const Title = ({ children, className }: { children: ReactNode; className?: string }) =>
  <h3 className={cn("font-heading text-[2.5rem] leading-[1.02] text-balance", className)}>{children}</h3>

const Body = ({ children, className }: { children: ReactNode; className?: string }) =>
  <p className={cn("mt-3 text-[1.0625rem] leading-snug text-pretty text-white/75", className)}>{children}</p>

function Stat({ value, label }: { value: ReactNode; label: string }) {
  return (
    <div className="min-w-0">
      <p className="font-heading text-[1.75rem] leading-none tabular-nums">{value}</p>
      <p className="mt-1 text-[0.8125rem] text-white/55">{label}</p>
    </div>
  )
}

/** One story card. `led` places a vibe LED panel full-bleed, or as a band at the top. */
function Card({ palette, panel, led = "full", energy = 0.45, image, children }: {
  palette: Palette; panel?: Look; led?: "full" | "top"; energy?: number; image?: string; children: ReactNode
}) {
  const still = !!useReducedMotion()
  return (
    <div className="relative isolate flex size-full flex-col overflow-hidden rounded-[1.75rem] text-white shadow-[0_30px_80px_-30px_rgb(0_0_0/0.9)]" style={{ background: palette.ground }}>
      {image && (
        <>
          <Art src={image} title="" className="absolute inset-0 -z-2 size-full text-[0px]" />
          <span className="absolute inset-0 -z-1 bg-linear-to-t from-black via-black/70 to-black/10" />
        </>
      )}
      {panel && (
        <>
          <LedMatrix look={panel} energy={energy} still={still} cols={26}
            className={cn("absolute inset-x-0 top-0 -z-2 w-full", led === "full" ? "h-full" : "h-[48%]")} />
          <span className="absolute inset-0 -z-1"
            style={{ background: led === "full"
              ? "linear-gradient(to top, rgb(0 0 0 / 0.85), rgb(0 0 0 / 0.45) 55%, rgb(0 0 0 / 0.15))"
              : `linear-gradient(to bottom, transparent 18%, ${palette.ground} 48%)` }} />
        </>
      )}
      <div className="flex min-h-0 flex-1 flex-col p-7 pt-12">{children}</div>
    </div>
  )
}

function Ranked({ items, palette }: { items: { name: string; sub?: string; value: number; art?: string }[]; palette: Palette }) {
  const max = Math.max(...items.map((item) => item.value))
  return (
    <ol className="grid gap-3">
      {items.map((item, i) => (
        <Rise key={item.name} delay={0.25 + i * 0.07}>
          <li className="grid grid-cols-[1.25rem_minmax(0,1fr)_auto] items-center gap-x-3">
            <span className="text-sm text-white/45 tabular-nums">{i + 2}</span>
            <div className="flex min-w-0 items-center gap-3">
              {item.art !== undefined && <Art src={item.art} title={item.name} className="size-10 rounded-md text-sm" />}
              <div className="min-w-0 flex-1">
                <p className="truncate font-medium">{item.name}</p>
                {item.sub ? <p className="truncate text-sm text-white/55">{item.sub}</p> : <div className="mt-1.5"><DotMeter value={item.value} max={max} ink={palette.ink} dim={palette.dim} delay={0.4 + i * 0.08} /></div>}
              </div>
            </div>
            <span className="text-sm text-white/65 tabular-nums">{item.value}</span>
          </li>
        </Rise>
      ))}
    </ol>
  )
}

function Legend({ items }: { items: { label: string; value: string; color: string; icon?: string }[] }) {
  return (
    <ul className="grid grid-cols-2 gap-x-4 gap-y-2 text-sm">
      {items.map((item) => (
        <li key={item.label} className="flex min-w-0 items-center gap-2">
          {item.icon ? <ServiceIcon service={item.icon} className="size-3.5 shrink-0" /> : <span className="size-2.5 shrink-0 rounded-full" style={{ background: item.color }} />}
          <span className="truncate text-white/80">{item.label}</span>
          <span className="ml-auto text-white/50 tabular-nums">{item.value}</span>
        </li>
      ))}
    </ul>
  )
}

const HOURS = ["8", "9", "10", "11", "12", "1", "2", "3", "4", "5"]

function Axis({ labels, highlight = [] }: { labels: string[]; highlight?: number[] }) {
  return (
    <div className="mt-2 grid text-center text-xs text-white/45 tabular-nums" style={{ gridTemplateColumns: `repeat(${labels.length}, minmax(0, 1fr))` }}>
      {labels.map((label, i) => <span key={label + i} className={cn(highlight.includes(i) && "text-white")}>{label}</span>)}
    </div>
  )
}

// ── The cards ──────────────────────────────────────────────────────────────

const genreMix = [
  { label: "Electronic", value: 31, color: P.ice.ink },
  { label: "House", value: 18, color: P.amber.ink },
  { label: "Deep House", value: 12, color: P.sky.ink },
  { label: "Drum & Bass", value: 11, color: P.moss.ink },
  { label: "Indie Rock", value: 9, color: P.coral.ink },
  { label: "Psych Rock", value: 8, color: P.violet.ink },
  { label: "Jazz", value: 5, color: P.rose.ink },
  { label: "Everything else", value: 6, color: P.chalk.dim },
]

const badges = [
  { name: "The Explorer", who: "Terry Nutkins", why: "279 artists" },
  { name: "The Devotee", who: "Quinn", why: "74 Tame Impala" },
  { name: "Head of Synthwave", who: "Alpha Orionis", why: "56 The Midnight" },
  { name: "Crowd Pleaser", who: "Casey", why: "0.41 hearts a track" },
  { name: "Early Bird", who: "Ed", why: "First track 9 times" },
  { name: "Closing Time", who: "Drew", why: "Last track 7 times" },
  { name: "Skip Happy", who: "Bob", why: "31 skips" },
  { name: "Vibe Curator", who: "MArk T", why: "11 hours of vibes" },
]
const badgeLooks = looksFor(badges.map((badge) => badge.name))

/** Who was playing, by ten minutes, across a week; Wednesday ran unbroken. */
function playing(day: number, slot: number): boolean {
  if (day === 2) return slot >= 5 && slot < 45
  const lunch = slot >= 24 && slot < 31
  const seed = (Math.imul(day + 3, 2654435761) ^ Math.imul(slot + 11, 40503)) >>> 0
  return !lunch && slot < 56 && seed % 5 !== 0
}

const discoveries = ["0b29a7864aa4", "75bdc7d4bfac", "c80c2bc048e1", "b53603343045", "e71de9d8a957", "93000fc60336", "1f3cabb6426d", "c4794a90055d", "eff822f3d77f"]

interface Story { id: string; chapter: string; card: () => ReactNode }

const STORIES: Story[] = [
  // The office
  { id: "cover", chapter: "The office", card: () => (
    <Card palette={P.amber} panel={look("rain", P.amber, 3, 124)} energy={0.7}>
      <Rise><Label className="text-white/75">Fair Play presents</Label></Rise>
      <div className="my-auto">
        <DotText text={"TRACK\nRECORD"} ink={P.amber.ink} dim={P.amber.dim} />
      </div>
      <Rise delay={0.9}>
        <Title className="text-[2rem]">November 2026</Title>
        <Body>Everything the office played, counted.</Body>
      </Rise>
    </Card>
  ) },
  { id: "hours", chapter: "The office", card: () => (
    <Card palette={P.ice}>
      <Label>Total airtime</Label>
      <div className="mt-8 w-[78%]"><DotText text="79" ink={P.ice.ink} dim={P.ice.dim} pad={0} /></div>
      <Rise delay={0.6}>
        <Title className="mt-5">hours of music</Title>
        <Body>Three days and seven hours, back to back. After skips, 71 of them were actually heard.</Body>
      </Rise>
      <Rise delay={0.9} className="mt-auto grid grid-cols-3 gap-3 border-t border-white/12 pt-5">
        <Stat value="1,226" label="tracks" />
        <Stat value="612" label="artists" />
        <Stat value="20" label="people" />
      </Rise>
    </Card>
  ) },
  { id: "first", chapter: "The office", card: () => (
    <Card palette={P.teal} panel={look("ripple", P.teal, 11, 70)} led="top">
      <Label>Where it began</Label>
      <div className="mx-auto mt-10 w-[70%]"><DotText text="08:52" ink={P.teal.ink} dim={P.teal.dim} /></div>
      <Rise delay={0.7} className="mt-auto">
        <Title>It started with Teardrop</Title>
        <Body>Massive Attack, Wednesday 11 November. The first track ever requested. Moody start.</Body>
      </Rise>
    </Card>
  ) },
  // The music
  { id: "artist", chapter: "The music", card: () => (
    <Card palette={P.violet} image={art("9ba71ad73d18")}>
      <Label className="text-white/75">Office top artist</Label>
      <Rise delay={0.15} className="mt-auto">
        <div className="w-[38%]"><DotText text="74" ink={P.violet.ink} dim={P.violet.dim} pad={0} /></div>
        <Title className="mt-3 text-[2.75rem]">Tame Impala</Title>
        <Body className="mt-1">plays. Roughly one in every 17 tracks.</Body>
      </Rise>
      <div className="mt-6">
        <Ranked palette={P.violet} items={[
          { name: "The Midnight", value: 56 }, { name: "M83", value: 33 }, { name: "Fred again..", value: 24 },
        ]} />
      </div>
    </Card>
  ) },
  { id: "track", chapter: "The music", card: () => (
    <Card palette={P.chalk}>
      <Label>Track of the month</Label>
      <Rise delay={0.1} className="mt-5">
        <Art src={art("9ba71ad73d18")} title="New Person, Same Old Mistakes" className="aspect-square w-[62%] -rotate-3 rounded-2xl text-6xl shadow-[0_24px_50px_-18px_rgb(0_0_0/0.9)]" />
      </Rise>
      <Rise delay={0.3} className="mt-6">
        <Title className="text-[2.1rem]">New Person, Same Old Mistakes</Title>
        <Body className="mt-1.5">Tame Impala. Requested 6 times. Fitting.</Body>
      </Rise>
      <div className="mt-auto">
        <Ranked palette={P.chalk} items={[
          { name: "hyperspeed", sub: "sunflwr", value: 4, art: art("0b29a7864aa4") },
          { name: "HIGH SPEED", sub: "Nicolas", value: 4, art: art("75bdc7d4bfac") },
          { name: "Midnight City", sub: "M83", value: 4, art: "" },
        ]} />
      </div>
    </Card>
  ) },
  { id: "albums", chapter: "The music", card: () => (
    <Card palette={P.peach}>
      <Label>Top albums</Label>
      <Title className="mt-2 text-[2.1rem]">Start to finish, mostly Currents</Title>
      <div className="mt-auto [&_ul]:grid-cols-2! [&_ul]:gap-x-4! [&_ul]:gap-y-4!">
        <Covers label="Top albums" items={[
          { id: "a1", title: "Currents", subtitle: "Tame Impala, 52 plays", art: art("9ba71ad73d18"), onOpen: () => {} },
          { id: "a2", title: "Endless Summer", subtitle: "The Midnight, 31", art: "", onOpen: () => {} },
          { id: "a3", title: "Actual Life 3", subtitle: "Fred again.., 19", art: art("4e24204b31ca"), onOpen: () => {} },
          { id: "a4", title: "The Slow Rush", subtitle: "Tame Impala, 17", art: art("1376cbfbd23d"), onOpen: () => {} },
        ]} />
      </div>
    </Card>
  ) },
  { id: "genres", chapter: "The music", card: () => (
    <Card palette={P.chalk}>
      <Label>Genre mix</Label>
      <Title className="mt-2">Mostly electronic, secretly indie</Title>
      <div className="mx-auto my-auto w-[72%]"><Waffle parts={genreMix.map((g) => ({ value: g.value, color: g.color }))} dim={P.chalk.dim} /></div>
      <Rise delay={1}><Legend items={genreMix.map((g) => ({ label: g.label, value: `${g.value}%`, color: g.color }))} /></Rise>
    </Card>
  ) },
  { id: "one-and-done", chapter: "The music", card: () => (
    <Card palette={P.gold}>
      <Label>One and done</Label>
      <div className="mx-auto mt-6 w-[86%]">
        <DotField cols={25} rows={25} ink={P.gold.ink} dim={P.gold.dim}
          at={(col, row, t) => {
            const i = row * 25 + col
            if (i >= 612) return 0
            const shown = i / 612 < grow(t, 0.2, 1.6)
            if (!shown) return 0
            return i < 154 ? 2 : 1
          }} />
      </div>
      <Rise delay={1.2} className="mt-auto">
        <Title><span className="tabular-nums">458</span> of 612 artists got one play</Title>
        <Body>Three in four never came back. The bright ones did.</Body>
      </Rise>
    </Card>
  ) },
  { id: "discoveries", chapter: "The music", card: () => (
    <Card palette={P.cyan}>
      <Label>New to the office</Label>
      <div className="mt-6 grid grid-cols-3 gap-2">
        {discoveries.map((id, i) => (
          <Rise key={id} delay={0.05 * i}><Art src={art(id)} title={id} className="aspect-square w-full rounded-lg" /></Rise>
        ))}
      </div>
      <div className="mt-auto w-[52%]"><DotText text="214" ink={P.cyan.ink} dim={P.cyan.dim} pad={0} delay={0.5} /></div>
      <Rise delay={1}>
        <Title className="mt-4 text-[2rem]">artists played here for the first time</Title>
        <Body>Quinn found 61 of them. Terry found 88.</Body>
      </Rise>
    </Card>
  ) },
  // The clock
  { id: "hours-of-day", chapter: "The clock", card: () => (
    <Card palette={P.sky}>
      <Label>The office clock</Label>
      <Title className="mt-2">11am is peak hour</Title>
      <Body>Then lunch hits. Noon is the quietest hour of the day, 38 tracks all month.</Body>
      <div className="mt-auto">
        <DotBars values={[174, 166, 176, 216, 38, 81, 133, 157, 64, 21]} rows={18} bar={3} ink={P.sky.ink} dim={P.sky.dim} accent="#ffffff" highlight={[3]} />
        <Axis labels={HOURS} highlight={[3, 4]} />
      </div>
      <Rise delay={1} className="mt-5 border-t border-white/12 pt-4 text-sm text-white/60">Quietest slot of the week: Tuesday 9am, 3 tracks all month.</Rise>
    </Card>
  ) },
  { id: "genre-clock", chapter: "The clock", card: () => {
    const hours = ["deep house", "deep house", "house", "house", "jazz", "jazz house", "electronic", "drum & bass", "drum & bass", "psychedelic rock"]
    return (
      <Card palette={P.chalk}>
        <Label>Mood by hour</Label>
        <Title className="mt-2 text-[2.1rem]">Mornings are deep house. Three o’clock is drum and bass.</Title>
        <div className="mt-auto">
          <DotBars values={[9, 11, 12, 14, 4, 7, 10, 13, 9, 6]} rows={16} bar={3} ink={P.chalk.ink} dim={P.chalk.dim} colors={hours.map((g) => lookFor(g).palette.ink)} />
          <Axis labels={HOURS} />
        </div>
        <Rise delay={0.9} className="mt-5">
          <Legend items={[
            { label: "Deep House", value: "8–10", color: lookFor("deep house").palette.ink },
            { label: "House", value: "10–12", color: lookFor("house").palette.ink },
            { label: "Jazz", value: "lunch", color: lookFor("jazz").palette.ink },
            { label: "Drum & Bass", value: "3–5", color: lookFor("drum & bass").palette.ink },
          ]} />
        </Rise>
      </Card>
    )
  } },
  { id: "week", chapter: "The clock", card: () => (
    <Card palette={P.coral}>
      <Label className="text-white/75">Friday energy</Label>
      <div className="mt-6 w-[64%]"><DotText text="+27%" ink={P.coral.ink} dim={P.coral.dim} pad={0} /></div>
      <Rise delay={0.6}>
        <Body>Fridays play 27% more than Mondays. Tuesday is the quiet one.</Body>
      </Rise>
      <div className="mt-auto">
        <DotBars values={[254, 198, 232, 220, 322]} rows={14} bar={5} gap={2} ink={P.coral.ink} dim={P.coral.dim} accent="#ffffff" highlight={[4]} />
        <Axis labels={["Mon", "Tue", "Wed", "Thu", "Fri"]} highlight={[4]} />
      </div>
    </Card>
  ) },
  { id: "busiest", chapter: "The clock", card: () => (
    <Card palette={P.gold} panel={look("pulse", P.gold, 2, 126)} energy={0.4}>
      <Label className="text-white/75">Busiest day</Label>
      <div className="my-auto"><DotText text="127" ink={P.gold.ink} dim={P.gold.dim} /></div>
      <Rise delay={0.8}>
        <Title>Friday 4 December</Title>
        <Body>127 tracks. A normal day is about 65. Did anyone do any work?</Body>
      </Rise>
    </Card>
  ) },
  { id: "loudest", chapter: "The clock", card: () => (
    <Card palette={P.rose} image={art("9be3a67e3a79")}>
      <Label className="text-white/75">Loudest moment</Label>
      <div className="mt-auto">
        <DotField cols={30} rows={3} ink="#fff" dim={P.rose.dim}
          at={(col, row, t) => {
            const level = 24.6 * grow(t, 0.3, 1.2) + Math.sin(t * 9 + row) * 0.8
            if (col >= level) return 0
            return col < 18 ? "#9EE0A8" : col < 24 ? "#F2C46B" : "#FF6B5A"
          }} />
        <div className="mt-2 flex justify-between text-xs text-white/50"><span>0</span><span>82%</span><span>100</span></div>
      </div>
      <Rise delay={0.8} className="mt-6">
        <Title>Insomnia, at 82%</Title>
        <Body>Faithless, 4:47pm on Friday 4 December. Someone requested it and the volume followed.</Body>
      </Rise>
    </Card>
  ) },
  { id: "run", chapter: "The clock", card: () => (
    <Card palette={P.lime}>
      <Label>Longest run without silence</Label>
      <Title className="mt-2 text-[2.75rem]">6 hours 42 minutes</Title>
      <Body>Wednesday 25 November, 8:50am to 3:32pm. 97 tracks, not one gap.</Body>
      <div className="mt-auto">
        <div className="grid grid-cols-[2.25rem_minmax(0,1fr)] items-center gap-x-2 gap-y-2.5">
          {["Mon", "Tue", "Wed", "Thu", "Fri"].map((name, day) => (
            <div key={name} className="contents">
              <span className={cn("text-xs", day === 2 ? "text-white" : "text-white/45")}>{name}</span>
              <DotField cols={30} rows={2} ink={P.lime.ink} dim={P.lime.dim} glow={day === 2}
                at={(col, _row, t) => {
                  if (col / 30 > grow(t, 0.2 + day * 0.12, 1.2)) return 0
                  if (!playing(day, col * 2)) return 0
                  return day === 2 ? "#ffffff" : 1
                }} />
            </div>
          ))}
        </div>
        <div className="mt-2 ml-[2.75rem] flex justify-between text-xs text-white/45"><span>8am</span><span>12</span><span>6pm</span></div>
      </div>
    </Card>
  ) },
  // Behind the speakers
  { id: "finished", chapter: "Behind the speakers", card: () => (
    <Card palette={P.teal}>
      <Label>Played to the end</Label>
      <div className="relative mx-auto mt-8 w-[80%]">
        <DotRing share={0.68} ink={P.teal.ink} dim={P.teal.dim} />
        <div className="absolute inset-0 grid place-items-center"><span className="font-heading text-6xl tabular-nums">68%</span></div>
      </div>
      <Rise delay={1} className="mt-auto">
        <Title className="text-[2.1rem]">Two in three tracks made it all the way</Title>
        <Body>The rest were skipped or cut short. Average listen: 3 minutes 12.</Body>
      </Rise>
    </Card>
  ) },
  { id: "skipped", chapter: "Behind the speakers", card: () => (
    <Card palette={P.magenta}>
      <Label>Most skipped</Label>
      <Rise delay={0.1} className="relative mt-6 h-56">
        <Art src={art("bc4a225debee")} title="Running In The 90's" className="absolute top-0 left-[6%] aspect-square w-[58%] -rotate-6 rounded-2xl opacity-40 grayscale" />
        <Art src={art("bc4a225debee")} title="Running In The 90's" className="absolute top-3 right-[6%] aspect-square w-[58%] rotate-3 rounded-2xl shadow-[0_24px_50px_-18px_rgb(0_0_0/0.9)]" />
      </Rise>
      <Rise delay={0.35}>
        <Title className="text-[2.2rem]">Running In The 90’s</Title>
        <Body>Skipped 9 times, on average 41 seconds in. Requested 11 times. Someone keeps trying.</Body>
      </Rise>
      <Rise delay={0.6} className="mt-auto grid grid-cols-2 gap-3 border-t border-white/12 pt-5">
        <Stat value="14%" label="of tracks skipped" />
        <Stat value="Bob" label="most skips, 31" />
      </Rise>
    </Card>
  ) },
  { id: "vibes", chapter: "Behind the speakers", card: () => (
    <Card palette={P.chalk}>
      <Label>Vibes</Label>
      <Title className="mt-2">43 hours on vibes</Title>
      <Body className="mt-1.5">Deep House kept the office going for 18 of them.</Body>
      <div className="mt-auto grid grid-cols-2 gap-3 [&_button]:h-28">
        {[["Deep House", 212], ["Office Mix", 140], ["Jazz House", 81], ["Drum & Bass", 74]].map(([name, count], i) => (
          <Rise key={name} delay={0.2 + i * 0.08}><Crate name={name as string} count={count as number} look={lookFor(name as string)} onOpen={() => {}} /></Rise>
        ))}
      </div>
    </Card>
  ) },
  { id: "who-chose", chapter: "Behind the speakers", card: () => {
    const parts = [
      { label: "Requests", value: 61, color: "#ffffff" },
      { label: "Vibes", value: 22, color: P.ice.ink },
      { label: "Autoplay", value: 9, color: P.amber.ink },
      { label: "Takeovers", value: 8, color: P.magenta.ink },
    ]
    return (
      <Card palette={P.sky}>
        <Label>Who chose the music</Label>
        <Title className="mt-2">Nobody picked 9% of it</Title>
        <Body>Autoplay filled the gaps when the queue ran dry. Mostly after 4pm.</Body>
        <div className="mt-auto"><Waffle parts={parts} cols={20} rows={10} dim={P.sky.dim} /></div>
        <Rise delay={1} className="mt-5"><Legend items={parts.map((p) => ({ label: p.label, value: `${p.value}%`, color: p.color }))} /></Rise>
      </Card>
    )
  } },
  { id: "takeovers", chapter: "Behind the speakers", card: () => (
    <Card palette={P.magenta} panel={look("checker", P.magenta, 9, 118)} energy={0.55}>
      <Label className="text-white/75">Speaker takeovers</Label>
      <div className="my-auto w-[44%]"><DotText text="14" ink={P.magenta.ink} dim={P.magenta.dim} pad={0} /></div>
      <Rise delay={0.7}>
        <Title>times a phone grabbed the speaker</Title>
        <Body>3 hours 20 minutes of music from outside Fair Play. Thursday afternoons, mostly.</Body>
      </Rise>
    </Card>
  ) },
  { id: "repeat", chapter: "Behind the speakers", card: () => (
    <Card palette={P.coral}>
      <Label>On repeat</Label>
      <Rise delay={0.1} className="mt-4 flex items-end gap-4">
        <Art src={art("4e24204b31ca")} title="Victory Lap" className="size-28 rounded-xl shadow-[0_20px_40px_-16px_rgb(0_0_0/0.9)]" />
        <div className="grid gap-1 pb-1">
          <p className="font-heading text-2xl leading-tight">Victory Lap</p>
          <p className="text-sm text-white/60">Fred again..</p>
        </div>
      </Rise>
      <Rise delay={0.25}><Body>Played three days running, 24 to 26 November. Nobody complained.</Body></Rise>
      <div className="my-auto h-px bg-white/12" />
      <Label>The comeback</Label>
      <Rise delay={0.5} className="mt-3">
        <Title className="text-[2.1rem]">Teardrop came back after 23 days</Title>
        <Body>The office’s first ever track, requested again on 4 December by someone new.</Body>
      </Rise>
    </Card>
  ) },
  { id: "hearts", chapter: "Behind the speakers", card: () => (
    <Card palette={P.rose}>
      <Label>Most liked</Label>
      <Rise delay={0.1} className="mt-5">
        <Art src={art("4e24204b31ca")} title="Victory Lap" className="aspect-square w-[54%] rounded-2xl shadow-[0_24px_50px_-18px_rgb(0_0_0/0.9)]" />
      </Rise>
      <Rise delay={0.25} className="mt-5">
        <Title className="text-[2.2rem]">Victory Lap, 4 hearts</Title>
      </Rise>
      <div className="mt-5">
        <Ranked palette={P.rose} items={[
          { name: "Gammy Elbow", sub: "DJ Zinc", value: 3, art: art("5c6f8f6f81d5") },
          { name: "Don’t Come In", sub: "Serum", value: 3, art: art("8f378caa2546") },
        ]} />
      </div>
      <Rise delay={0.7} className="mt-auto border-t border-white/12 pt-4 text-sm text-white/60">
        11 likes were taken back. Cinema (Skrillex Remix) lost two in one afternoon.
      </Rise>
    </Card>
  ) },
  { id: "sources", chapter: "Behind the speakers", card: () => (
    <Card palette={P.chalk}>
      <Label>Where it came from</Label>
      <Title className="mt-2">Tidal, by a nose</Title>
      <div className="mx-auto my-auto w-[70%]">
        <Waffle parts={[{ value: 50, color: "#7FB8F2" }, { value: 45, color: "#F48A5A" }, { value: 5, color: "#6ED39A" }]} dim={P.chalk.dim} />
      </div>
      <Rise delay={1}>
        <Legend items={[
          { label: "Tidal", value: "50%", color: "", icon: "tidal" },
          { label: "YouTube Music", value: "45%", color: "", icon: "ytmusic" },
          { label: "Spotify", value: "5%", color: "", icon: "spop" },
        ]} />
        <p className="mt-4 border-t border-white/12 pt-4 text-sm text-white/60">78 tracks refused to play. 56 of them were Tidal’s.</p>
      </Rise>
    </Card>
  ) },
  { id: "merge-conflict", chapter: "Behind the speakers", card: () => (
    <Card palette={P.amber} panel={look("bars", P.amber, 21, 96)} energy={0.35}>
      <Label className="text-white/75">The house band</Label>
      <div className="my-auto"><DotText text="41:00" ink={P.amber.ink} dim={P.amber.dim} /></div>
      <Rise delay={0.7}>
        <Title>Merge Conflict airtime</Title>
        <Body>Two sessions, 41 minutes. A promising office debut. Practise more.</Body>
      </Rise>
    </Card>
  ) },
  { id: "library", chapter: "Behind the speakers", card: () => (
    <Card palette={P.moss}>
      <Label>The library</Label>
      <Title className="mt-2">Grew by 142 tracks</Title>
      <Body>Quinn added 88 of them. Electronic is still the biggest crate.</Body>
      <div className="mt-auto">
        <DotBars values={[60, 64, 64, 71, 80, 82, 95, 101, 104, 104, 118, 122, 130, 151, 160, 171, 180, 190, 202]} rows={16} bar={1} gap={1} ink={P.moss.ink} dim={P.moss.dim} accent="#ffffff" highlight={[18]} />
        <div className="mt-2 flex justify-between text-xs text-white/45"><span>11 Nov</span><span>7 Dec</span></div>
      </div>
    </Card>
  ) },
  // The people
  { id: "listeners", chapter: "The people", card: () => (
    <Card palette={P.chalk}>
      <Label>Three kinds of listener</Label>
      <div className="mt-6 grid flex-1 grid-rows-3 gap-3">
        {[
          { who: "Terry Nutkins", what: "The explorer", detail: "279 artists in 450 requests. Nobody digs deeper.", look: look("orbit", P.teal, 4) },
          { who: "Quinn", what: "The devotee", detail: "Every one of the office’s 74 Tame Impala plays.", look: look("swirl", P.violet, 8, 112) },
          { who: "Alpha Orionis", what: "Head of synthwave", detail: "56 plays of The Midnight. Nobody else played one.", look: look("wave", P.magenta, 13) },
        ].map((person, i) => (
          <Rise key={person.who} delay={0.1 + i * 0.12} className="relative isolate overflow-hidden rounded-2xl p-4">
            <LedMatrix look={person.look} energy={0.5} cols={30} className="absolute inset-0 -z-2 size-full" />
            <span className="absolute inset-0 -z-1 bg-linear-to-r from-black/80 via-black/55 to-black/10" />
            <p className="text-sm text-white/65">{person.what}</p>
            <p className="font-heading text-[1.75rem] leading-tight">{person.who}</p>
            <p className="mt-1 max-w-[85%] text-sm text-white/75">{person.detail}</p>
          </Rise>
        ))}
      </div>
    </Card>
  ) },
  { id: "crowd-pleaser", chapter: "The people", card: () => (
    <Card palette={P.peach}>
      <Label>Crowd pleaser</Label>
      <div className="mt-5 grid grid-cols-2 gap-2">
        {["5c6f8f6f81d5", "8e9026c1fe77", "ed317f29c91a", "43a2b2ade924"].map((id, i) => (
          <Rise key={id} delay={0.06 * i}><Art src={art(id)} title={id} className="aspect-square w-full rounded-xl" /></Rise>
        ))}
      </div>
      <Rise delay={0.4} className="mt-auto">
        <Title className="text-[3rem]">Casey</Title>
        <Body>15 hearts from 37 requests, the best hit rate in the office. Gammy Elbow did the heavy lifting.</Body>
      </Rise>
    </Card>
  ) },
  { id: "trendsetter", chapter: "The people", card: () => (
    <Card palette={P.violet}>
      <Label>Trendsetter</Label>
      <Title className="mt-2">Alpha Orionis played Fred again.. first</Title>
      <Body>13 November. Within a week, four other people were requesting him too.</Body>
      <div className="mt-auto">
        <div className="grid grid-cols-[4.5rem_minmax(0,1fr)] items-center gap-x-3 gap-y-3">
          {["Alpha", "Quinn", "Casey", "Ed", "Terry"].map((name, person) => {
            const first = person === 0 ? 1 : 2 + person * 1.4
            return (
              <div key={name} className="contents">
                <span className={cn("truncate text-sm", person === 0 ? "text-white" : "text-white/55")}>{name}</span>
                <DotField cols={21} rows={1} ink={P.violet.ink} dim={P.violet.dim}
                  at={(col, _row, t) => {
                    if (col < Math.floor(first) || col / 21 > grow(t, 0.3 + person * 0.15, 1.2)) return 0
                    if (col === Math.floor(first)) return person === 0 ? "#ffffff" : 2
                    return (col * 7 + person * 3) % 3 === 0 ? 2 : 0
                  }} />
              </div>
            )
          })}
        </div>
        <div className="mt-2 ml-[5.25rem] flex justify-between text-xs text-white/45"><span>13 Nov</span><span>3 Dec</span></div>
      </div>
    </Card>
  ) },
  { id: "twins", chapter: "The people", card: () => (
    <Card palette={P.cyan}>
      <Label>Taste twins</Label>
      <div className="mt-8"><DotVenn a={P.rose.ink} b={P.cyan.ink} dim={P.cyan.dim} /></div>
      <div className="mt-3 flex justify-between text-sm"><span style={{ color: P.rose.ink }}>Quinn</span><span style={{ color: P.cyan.ink }}>Terry Nutkins</span></div>
      <Rise delay={1} className="mt-auto">
        <Title>38% of their artists in common</Title>
        <Body>The closest match in the office. Meanwhile Casey and Drew share none at all.</Body>
      </Rise>
    </Card>
  ) },
  { id: "badges", chapter: "The people", card: () => (
    <Card palette={P.chalk}>
      <Label>This month’s badges</Label>
      <div className="mt-5 grid flex-1 grid-cols-2 gap-2.5">
        {badges.map((badge, i) => (
          <Rise key={badge.name} delay={0.05 * i} className="relative isolate flex flex-col justify-end overflow-hidden rounded-xl p-3">
            <LedMatrix look={badgeLooks[i]} energy={0.4} cols={16} className="absolute inset-0 -z-2 size-full" />
            <span className="absolute inset-0 -z-1 bg-linear-to-t from-black/85 via-black/45 to-transparent" />
            <p className="font-heading text-[1.0625rem] leading-tight">{badge.name}</p>
            <p className="text-xs text-white/70">{badge.who}</p>
            <p className="text-xs text-white/45">{badge.why}</p>
          </Rise>
        ))}
      </div>
    </Card>
  ) },
  // Your month
  { id: "you", chapter: "Your month", card: () => (
    <Card palette={P.violet}>
      <Label className="text-white/75">Quinn, your month</Label>
      <div className="my-auto"><DotText text={"31%"} ink={P.violet.ink} dim={P.violet.dim} /></div>
      <Rise delay={0.7}>
        <Title>of everything the office heard</Title>
        <Body>386 requests, 25 hours of airtime. Second only to Terry.</Body>
      </Rise>
    </Card>
  ) },
  { id: "you-tops", chapter: "Your month", card: () => (
    <Card palette={P.chalk}>
      <Label>Quinn, at a glance</Label>
      <div className="mt-6 grid gap-5">
        {[
          { label: "Top artist", value: "Tame Impala", art: art("dd63609768fe") },
          { label: "Top track", value: "New Person, Same Old Mistakes", art: art("9ba71ad73d18") },
          { label: "Top genre", value: "Psychedelic Rock", art: "" },
          { label: "Taste twin", value: "Terry Nutkins", art: "" },
        ].map((row, i) => (
          <Rise key={row.label} delay={0.08 * i} className="flex items-center gap-4">
            <Art src={row.art || undefined} title={row.value} className="size-14 rounded-xl text-xl" />
            <div className="min-w-0">
              <p className="text-sm text-white/55">{row.label}</p>
              <p className="truncate font-heading text-xl">{row.value}</p>
            </div>
          </Rise>
        ))}
      </div>
      <Rise delay={0.5} className="mt-auto grid grid-cols-3 gap-3 border-t border-white/12 pt-5">
        <Stat value="142" label="artists" />
        <Stat value="11%" label="skipped" />
        <Stat value="9" label="hearts given" />
      </Rise>
    </Card>
  ) },
  { id: "wrap", chapter: "Wrap", card: () => (
    <Card palette={P.amber} panel={look("mosaic", P.chalk, 5)} led="top" energy={0.6}>
      <div className="w-[70%]"><DotText text={"NOV\n2026"} ink={P.amber.ink} dim={P.amber.dim} pad={0} /></div>
      <Rise delay={0.6} className="mt-auto grid grid-cols-2 gap-x-4 gap-y-5">
        <Stat value="79h" label="of music" />
        <Stat value="1,226" label="tracks" />
        <Stat value="Tame Impala" label="top artist" />
        <Stat value="Fri 4 Dec" label="busiest day" />
        <Stat value="Deep House" label="top vibe" />
        <Stat value="68%" label="played to the end" />
      </Rise>
      <Rise delay={0.9} className="mt-7 flex gap-2">
        <Button size="lg">Play the top 20</Button>
        <Button size="lg" variant="glass">Share</Button>
      </Rise>
    </Card>
  ) },
]

const CHAPTERS = [...new Set(STORIES.map((story) => story.chapter))]
const SECONDS = 8

// ── Player ─────────────────────────────────────────────────────────────────

function Player() {
  const still = !!useReducedMotion()
  const [at, setAt] = useState({ index: 0, dir: 1 })
  const [paused, setPaused] = useState(still)
  const go = useCallback((step: number) => setAt(({ index }) => ({ index: Math.max(0, Math.min(STORIES.length - 1, index + step)), dir: step })), [])
  const jump = (index: number) => setAt((current) => ({ index, dir: index >= current.index ? 1 : -1 }))
  useEffect(() => {
    const key = (event: KeyboardEvent) => {
      if (event.key === "ArrowRight") go(1)
      else if (event.key === "ArrowLeft") go(-1)
      else if (event.key === " ") { event.preventDefault(); setPaused((p) => !p) }
    }
    window.addEventListener("keydown", key)
    return () => window.removeEventListener("keydown", key)
  }, [go])
  const story = STORIES[at.index]
  const slide = still ? 0 : 60

  return (
    <div className="flex flex-wrap items-start justify-center gap-10">
      <div className="relative aspect-[5/9] h-[min(46rem,calc(100dvh-8rem))]">
        <div className="absolute inset-x-4 top-4 z-10 flex gap-1" aria-hidden="true">
          {STORIES.map((s, i) => (
            <span key={s.id} className="h-[3px] flex-1 overflow-hidden rounded-full bg-white/25">
              {i < at.index && <span className="block size-full bg-white" />}
              {i === at.index && (
                <span key={`${s.id}-${at.index}`} className="block size-full origin-left bg-white"
                  onAnimationEnd={() => go(1)}
                  style={{ animation: `track-record-fill ${SECONDS}s linear forwards`, animationPlayState: paused ? "paused" : "running" }} />
              )}
            </span>
          ))}
        </div>
        <AnimatePresence initial={false} custom={at.dir}>
          <m.div key={story.id} custom={at.dir} className="absolute inset-0"
            variants={{
              enter: (dir: number) => ({ opacity: 0, x: dir * slide, scale: still ? 1 : 0.97 }),
              center: { opacity: 1, x: 0, scale: 1 },
              exit: (dir: number) => ({ opacity: 0, x: -dir * slide, scale: still ? 1 : 0.97 }),
            }}
            initial="enter" animate="center" exit="exit" transition={{ type: "spring", duration: 0.55, bounce: 0 }}>
            {story.card()}
          </m.div>
        </AnimatePresence>
        <button type="button" aria-label="Previous" onClick={() => go(-1)} className="absolute inset-y-12 left-0 z-10 w-[22%] rounded-l-[1.75rem] outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50" />
        <button type="button" aria-label="Next" onClick={() => go(1)} className="absolute inset-y-12 right-0 z-10 w-[22%] rounded-r-[1.75rem] outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50" />
      </div>

      <nav aria-label="Chapters" className="hidden w-60 gap-6 pt-2 lg:grid">
        <div className="flex items-center gap-3">
          <Button variant="player" size="icon" aria-label={paused ? "Play" : "Pause"} onClick={() => setPaused((p) => !p)}>
            {paused ? <PlayIcon weight="fill" /> : <PauseIcon weight="fill" />}
          </Button>
          <span className="text-sm text-white/55 tabular-nums">{at.index + 1} of {STORIES.length}</span>
        </div>
        {CHAPTERS.map((chapter) => (
          <div key={chapter} className="grid gap-1">
            <p className="text-sm text-white/45">{chapter}</p>
            {STORIES.map((s, i) => s.chapter === chapter && (
              <button key={s.id} type="button" onClick={() => jump(i)}
                className={cn("rounded-lg px-2 py-1 text-left text-sm outline-none transition-colors duration-150 hover:bg-white/8 focus-visible:ring-[3px] focus-visible:ring-ring/50",
                  i === at.index ? "bg-white/12 text-white" : "text-white/65")}>
                {s.id.replace(/-/g, " ").replace(/^./, (c) => c.toUpperCase())}
              </button>
            ))}
          </div>
        ))}
      </nav>
    </div>
  )
}

function Everything() {
  return (
    <div className="grid gap-14">
      {CHAPTERS.map((chapter) => (
        <section key={chapter} className="grid gap-5">
          <h2 className="font-heading text-3xl">{chapter}</h2>
          <div className="grid grid-cols-[repeat(auto-fill,minmax(20rem,1fr))] gap-6">
            {STORIES.filter((s) => s.chapter === chapter).map((s) => (
              <div key={s.id} className="aspect-[5/9]">{s.card()}</div>
            ))}
          </div>
        </section>
      ))}
    </div>
  )
}

export default function TrackRecord() {
  const [view, setView] = useState<"story" | "all">("story")
  useEffect(() => { document.title = "Track Record · prototype" }, [])
  return (
    <div className="dark h-dvh overflow-y-auto bg-[#08080a] text-white">
      <style>{"@keyframes track-record-fill { from { transform: scaleX(0) } to { transform: scaleX(1) } }"}</style>
      <header className="mx-auto flex max-w-[84rem] items-center justify-between gap-4 px-6 py-5">
        <h1 className="font-heading text-2xl">Track Record</h1>
        <div role="radiogroup" aria-label="View" className="flex gap-1 rounded-full bg-white/8 p-1">
          {(["story", "all"] as const).map((v) => (
            <button key={v} type="button" role="radio" aria-checked={view === v} onClick={() => setView(v)}
              className="h-8 rounded-full px-4 text-sm text-white/65 outline-none transition-colors duration-150 hover:text-white focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-checked:bg-white/15 aria-checked:text-white">
              {v === "story" ? "Story" : "Every card"}
            </button>
          ))}
        </div>
      </header>
      <main className="mx-auto max-w-[84rem] px-6 pb-16">{view === "story" ? <Player /> : <Everything />}</main>
    </div>
  )
}
