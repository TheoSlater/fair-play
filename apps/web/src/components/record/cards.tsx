/**
 * Track Record's cards: one renderer per kind the server sends. Each reads
 * its card's numbers, decides what's worth remarking on and draws it on LED
 * panels. Unknown kinds are skipped, so the server can add a story before
 * the app learns to tell it.
 */
import { cn } from "cn"
import type { ReactNode } from "react"
import { Art, Covers, Crate } from "@/components/library/parts"
import { DotBars, DotField, DotRing, DotText, DotVenn, Waffle, grow } from "@/components/stats/dots"
import { LedMatrix } from "@/components/vibes/LedMatrix"
import { PALETTES, lookFor, looksFor, type Look, type Palette, type Pattern } from "@/components/vibes/led"
import { sourceName } from "@/lib/format"
import type { RecordCard, RecordDeck } from "@/lib/api/types"
import { currentTerms } from "@/lib/instance"
import {
  WEEKDAYS, and, chooser, clock, count, dayOf, daysAndHours, duration, fraction, ledTime, longDay, longDuration,
  minutesSeconds, percent, periodWord, rangeLed, rangeTitle, read, shortDay, timeOf, type Reader,
} from "./copy"
import { Axis, Body, Card, Cover, Label, Legend, Note, Ranked, Rise, Stat, Title } from "./parts"

const P = PALETTES
/** The instance's word for the room ("office"). */
const room = () => currentTerms().room
const look = (pattern: Pattern, palette: Palette, seed = 7, bpm = 120): Look => ({ pattern, palette, seed, bpm })

/** Saturated colours for charts split into parts, where LED pastels blur together. */
const VIVID = ["#FF3B5C", "#FF9F1A", "#FFE03D", "#2EE57A", "#25B8FF", "#A35BFF", "#FF4FD8", "#9AA0A6"]

export const CHAPTER_NAMES: Record<string, string> = {
  get office() { return `The ${room()}` }, music: "The music", clock: "The clock", speakers: "Behind the speakers",
  people: "The people", you: "You", wrap: "Wrap",
}

interface Context {
  deck: RecordDeck
  d: Reader
  /** Picks among wordings, fixed for this deck and card. */
  say: <T>(...options: T[]) => T
}

type Renderer = (c: Context) => ReactNode

/** Draws a card, or null for a kind this app doesn't know. */
export function renderCard(card: RecordCard, deck: RecordDeck): ReactNode {
  const render = RENDERERS[card.kind]
  if (!render) return null
  return render({ deck, d: read(card.data), say: chooser(deck.seed, card.kind) })
}

export const knownKind = (kind: string) => kind in RENDERERS

/** A short name for a card in the chapter list. */
export const CARD_NAMES: Record<string, string> = {
  cover: "Cover", airtime: "Airtime", opener: "First up", quiet: "Quiet", "top-artist": "Top artist", "top-track": "Top track",
  "top-albums": "Top albums", genres: "Genres", "one-and-done": "One and done", get discoveries() { return `New to the ${room()}` },
  "peak-hour": "Peak hour", "genre-clock": "Mood by hour", weekdays: "The week", "busiest-day": "Busiest day",
  loudest: "Loudest moment", "longest-run": "Longest run", finished: "Played to the end", "most-skipped": "Skips",
  vibes: "Vibes", origins: "Who chose", takeovers: "Takeovers", "on-repeat": "On repeat", comeback: "The comeback",
  "most-liked": "Most liked", sources: "Sources", library: "The library", listeners: "Listeners",
  "crowd-pleaser": "Crowd pleaser", trendsetter: "Trendsetter", twins: "Taste twins", coincidences: "Coincidences",
  badges: "Badges", you: "Your share", "you-tops": "At a glance", wrap: "Wrap",
}

const track = (d: Reader) => ({ title: d.str("title") || "Untitled", artist: d.str("artist"), art: d.str("art") })

/** A number on an LED panel; big ones lose their thousands to fit. */
const ledNumber = (n: number) => (n >= 10000 ? `${Math.round(n / 1000)}K` : String(Math.round(n)))

/** The quieter LED width for a number: a two-digit number shouldn't fill the card. */
const ledWidth = (text: string) => `${Math.min(100, 20 + text.length * 14)}%`

const RENDERERS: Record<string, Renderer> = {
  // ── The office ───────────────────────────────────────────────────────────
  cover: ({ deck, say }) => (
    <Card palette={P.amber} panel={look("rain", P.amber, deck.seed % 97, 124)} energy={0.7}>
      <Rise><Label className="text-white/80">Fair Play presents</Label></Rise>
      <div className="my-auto"><DotText text={"TRACK\nRECORD"} ink={P.amber.ink} dim={P.amber.dim} /></div>
      <Rise delay={0.9}>
        <Title className="text-[clamp(1.75rem,4cqh,2.25rem)]">{rangeTitle(deck.from, deck.to)}</Title>
        <Body>{say(
          `Everything the ${room()} played, counted.`,
          "What the speakers heard, and who to thank.",
          `The ${room()}, told in its music.`,
        )}</Body>
      </Rise>
    </Card>
  ),

  quiet: ({ deck, d }) => (
    <Card palette={P.chalk} panel={look("crystal", P.chalk, 3, 60)} energy={0.2}>
      <Label>{rangeTitle(deck.from, deck.to)}</Label>
      <div className="my-auto w-[70%]"><DotText text={"SHH"} ink={P.chalk.ink} dim={P.chalk.dim} /></div>
      <Rise delay={0.6}>
        <Title>Nothing played</Title>
        <Body>{d.num("failed") > 0 ? `${count(d.num("failed"), "track")} tried and couldn’t start.` : "The speakers had the day off."}</Body>
      </Rise>
    </Card>
  ),

  airtime: ({ d, say }) => {
    const heard = d.num("heard")
    const hours = heard >= 3600
    const big = hours ? Math.round(heard / 3600) : Math.round(heard / 60)
    const played = d.num("played")
    let body: string
    if (heard >= 86400) {
      body = `${daysAndHours(heard).replace(/^./, (c) => c.toUpperCase())}, back to back.`
      if (played > heard * 1.1) body += ` Before skips it was ${duration(played)}.`
    } else {
      body = say(
        `${count(d.num("tracks"), "track")} from ${count(d.num("artists"), "artist")}.`,
        `That’s ${count(d.num("tracks"), "track")} and ${count(d.num("artists"), "different artist")}.`,
      )
    }
    return (
      <Card palette={P.ice}>
        <Label>Total airtime</Label>
        <div className="mt-8" style={{ width: ledWidth(String(big)) }}><DotText text={String(big)} ink={P.ice.ink} dim={P.ice.dim} pad={0} /></div>
        <Rise delay={0.6}>
          <Title className="mt-5">{hours ? (big === 1 ? "hour" : "hours") : (big === 1 ? "minute" : "minutes")} of music</Title>
          <Body>{body}</Body>
        </Rise>
        <Rise delay={0.9} className="mt-auto grid grid-cols-3 gap-3 border-t border-white/12 pt-5">
          <Stat value={d.num("tracks").toLocaleString()} label="tracks" />
          <Stat value={d.num("artists").toLocaleString()} label="artists" />
          <Stat value={d.num("people").toLocaleString()} label={d.num("people") === 1 ? "person" : "people"} />
        </Rise>
      </Card>
    )
  },

  opener: ({ d, say }) => {
    const t = track(d.obj("track"))
    const at = d.num("at")
    const hour = Number(ledTime(at).slice(0, 2))
    const first = d.bool("everFirst")
    const lines = [`${t.artist}, ${longDay(dayOf(at))}.`]
    if (first) lines.push(`The first track the ${room()} ever played.`)
    if (d.str("person")) lines.push(`Requested by ${d.str("person")}.`)
    if (hour < 9) lines.push(say("Early start.", "Before the kettle’s boiled."))
    return (
      <Card palette={P.teal} panel={look("ripple", P.teal, 11, 70)} led="top">
        <Label>{first ? "Where it all began" : "First up"}</Label>
        <div className="mx-auto mt-10 w-[70%]"><DotText text={ledTime(at)} ink={P.teal.ink} dim={P.teal.dim} /></div>
        <Rise delay={0.7} className="mt-auto">
          <Title>{first ? `It started with ${t.title}` : say(`${t.title} opened`, `${t.title} got things going`)}</Title>
          <Body>{lines.join(" ")}</Body>
        </Rise>
      </Card>
    )
  },

  // ── The music ────────────────────────────────────────────────────────────
  "top-artist": ({ d, say }) => {
    const runners = d.list("runnersUp")
    const share = d.num("share")
    const plays = d.num("plays")
    const lead = runners[0] ? plays - runners[0].num("plays") : plays
    let body = `plays. Roughly one in every ${Math.max(2, Math.round(1 / Math.max(share, 0.001)))} tracks.`
    if (share >= 0.15) body += say(` The ${room()} has a type.`, " Nobody’s surprised.")
    else if (runners[0] && lead <= plays * 0.1) body += ` ${runners[0].str("name")} was right behind.`
    const art = d.str("art")
    return (
      <Card palette={P.violet} image={art || undefined}>
        <Label className="text-white/80">Top artist</Label>
        <Rise delay={0.15} className="mt-auto">
          <div style={{ width: ledWidth(String(plays)) }}><DotText text={String(plays)} ink={P.violet.ink} dim={P.violet.dim} pad={0} /></div>
          <Title className="mt-3 text-[clamp(2rem,5cqh,2.75rem)]">{d.str("name")}</Title>
          <Body className="mt-1">{body}</Body>
        </Rise>
        {runners.length > 0 && (
          <div className="mt-6">
            <Ranked palette={P.violet} items={runners.map((r) => ({ name: r.str("name"), value: r.num("plays") }))} />
          </div>
        )}
      </Card>
    )
  },

  "top-track": ({ d, say }) => {
    const t = track(d.obj("track"))
    const plays = d.num("plays")
    const requested = d.num("requested")
    let body = `${t.artist}. ${requested >= plays ? `Requested ${plays} times.` : `Played ${plays} times.`}`
    if (plays >= 5) body += say(" Someone really means it.", " It earned its place.", " Fair play.")
    return (
      <Card palette={P.chalk}>
        <Label>{say("Track of the moment", "The one on repeat")}</Label>
        <Rise delay={0.1} className="mt-5"><Cover src={t.art} title={t.title} className="w-[min(62%,40cqh)] -rotate-3" /></Rise>
        <Rise delay={0.3} className="mt-6">
          <Title className="line-clamp-3">{t.title}</Title>
          <Body className="mt-1.5">{body}</Body>
        </Rise>
        <div className="mt-auto pt-4">
          <Ranked palette={P.chalk} items={d.list("runnersUp").map((r) => {
            const rt = track(r.obj("track"))
            return { name: rt.title, sub: rt.artist, value: r.num("plays"), art: rt.art }
          })} />
        </div>
      </Card>
    )
  },

  "top-albums": ({ d, say }) => {
    const albums = d.list("albums")
    return (
      <Card palette={P.peach}>
        <Label>Top albums</Label>
        <Title className="mt-2">{say(`Start to finish, mostly ${albums[0].str("title")}`, `${albums[0].str("title")}, front to back`)}</Title>
        <div className="mt-auto [&_ul]:grid-cols-2! [&_ul]:gap-x-4! [&_ul]:gap-y-4!">
          <Covers label="Top albums" items={albums.map((a, i) => ({
            id: `${i}`, title: a.str("title"), subtitle: `${a.str("artist")}, ${count(a.num("plays"), "play")}`,
            art: a.str("art"), onOpen: () => {},
          }))} />
        </div>
      </Card>
    )
  },

  genres: ({ d, say }) => {
    const parts = d.list("parts").map((p, i) => ({ label: p.str("name"), value: p.num("share"), color: VIVID[i % VIVID.length] }))
    if (d.num("rest") > 0.005) parts.push({ label: "Everything else", value: d.num("rest"), color: P.chalk.dim })
    const [top, second] = parts
    let title: string
    if (top.value < 0.12) title = say(`No single sound. ${parts.length} genres in the mix`, "A bit of everything")
    else if (top.value >= 0.3 || !second) title = `Mostly ${top.label}`
    else title = say(`Mostly ${top.label}, secretly ${second.label}`, `${top.label} first, ${second.label} close behind`)
    return (
      <Card palette={P.chalk}>
        <Label>Genre mix</Label>
        <Title className="mt-2">{title}</Title>
        <div className="mx-auto my-auto w-[min(72%,38cqh)] py-4"><Waffle parts={parts.map((p) => ({ value: p.value, color: p.color }))} dim={P.chalk.dim} /></div>
        <Rise delay={1}><Legend items={parts.map((p) => ({ label: p.label, value: percent(p.value), color: p.color }))} /></Rise>
      </Card>
    )
  },

  "one-and-done": ({ d, say }) => {
    const artists = d.num("artists")
    const once = d.num("once")
    const share = once / Math.max(1, artists)
    const side = Math.ceil(Math.sqrt(artists))
    const back = artists - once
    return (
      <Card palette={P.gold}>
        <Label>One and done</Label>
        <div className="mx-auto mt-6 w-[min(86%,46cqh)]">
          <DotField cols={side} rows={side} ink={P.gold.ink} dim={P.gold.dim}
            at={(col, row, t) => {
              const i = row * side + col
              if (i >= artists || i / artists > grow(t, 0.2, 1.6)) return 0
              return i < back ? 2 : 1
            }} />
        </div>
        <Rise delay={1.2} className="mt-auto">
          <Title><span className="tabular-nums">{once.toLocaleString()}</span> of {artists.toLocaleString()} artists got one play</Title>
          <Body>{fraction(share)} never came back. {say("The bright ones did.", "The lit ones got another go.")}</Body>
        </Rise>
      </Card>
    )
  },

  discoveries: ({ d, say }) => {
    const finders = d.list("finders")
    const n = d.num("count")
    const finderLine = finders.map((f, i) => i === 0 ? `${f.str("name")} found ${f.num("count")} of them.` : `${f.str("name")} found ${f.num("count")}.`).join(" ")
    return (
      <Card palette={P.cyan}>
        <Label>New to the {room()}</Label>
        <div className="mt-6 grid grid-cols-3 gap-2">
          {d.strings("art").slice(0, 9).map((src, i) => (
            <Rise key={src} delay={0.05 * i}><Art src={src} title="" className="aspect-square w-full rounded-lg" /></Rise>
          ))}
        </div>
        <div className="mt-auto pt-4" style={{ width: ledWidth(String(n)) }}><DotText text={String(n)} ink={P.cyan.ink} dim={P.cyan.dim} pad={0} delay={0.5} /></div>
        <Rise delay={1}>
          <Title className="mt-4">{n === 1 ? "artist" : "artists"} played here for the first time</Title>
          <Body>{finderLine || say("Fresh ears.", "New blood.")}</Body>
        </Rise>
      </Card>
    )
  },

  // ── The clock ────────────────────────────────────────────────────────────
  "peak-hour": ({ d, say }) => {
    const hours = d.numbers("hours")
    const from = d.num("from")
    const peak = d.num("peak")
    const labels = hours.map((_, i) => {
      const h = from + i
      return String(h > 12 ? h - 12 : h)
    })
    let body: string
    if (d.has("quiet") && d.num("quietPlays") < d.num("peakPlays") * 0.45) {
      const quiet = d.num("quiet")
      body = `${quiet === 12 || quiet === 13 ? say("Then lunch hits.", "Then everyone goes for lunch.") : `Then ${clock(quiet)} goes quiet.`} ${clock(quiet).replace(/^./, (c) => c.toUpperCase())} is the quietest hour, ${count(d.num("quietPlays"), "track")}.`
    } else {
      body = say("The rest of the day keeps pace.", "Steady either side of it.")
    }
    const slot = d.obj("quietSlot")
    return (
      <Card palette={P.sky}>
        <Label>The {room()} clock</Label>
        <Title className="mt-2">{clock(peak).replace(/^./, (c) => c.toUpperCase())} is peak hour</Title>
        <Body>{body}</Body>
        <div className="mt-auto pt-4">
          <DotBars values={hours} rows={18} bar={3} ink={P.sky.ink} dim={P.sky.dim} accent="#ffffff" highlight={[peak - from]} />
          <Axis labels={labels} highlight={[peak - from]} />
        </div>
        {d.has("quietSlot") && (
          <Rise delay={1} className="mt-5"><Note>{slot.num("plays")
            ? `Quietest slot of the week: ${WEEKDAYS[slot.num("weekday") - 1]}s at ${clock(slot.num("hour"))}, ${count(slot.num("plays"), "track")}.`
            : `${WEEKDAYS[slot.num("weekday") - 1]}s at ${clock(slot.num("hour"))} stayed silent every week.`}</Note></Rise>
        )}
      </Card>
    )
  },

  "genre-clock": ({ d }) => {
    const hours = d.list("hours")
    const morning = hours.filter((h) => h.num("hour") < 12).sort((a, b) => b.num("plays") - a.num("plays"))[0]
    const afternoon = hours.filter((h) => h.num("hour") >= 13).sort((a, b) => b.num("plays") - a.num("plays"))[0]
    let title: string
    if (morning && afternoon && morning.str("genre") !== afternoon.str("genre")) {
      title = `Mornings are ${morning.str("genre")}. ${clock(afternoon.num("hour")).replace(/^./, (c) => c.toUpperCase())} is ${afternoon.str("genre")}.`
    } else {
      const top = morning ?? afternoon ?? hours[0]
      title = `${top.str("genre")} sets the tone at ${clock(top.num("hour"))}`
    }
    const colours = hours.map((h) => lookFor(h.str("genre")).palette.ink)
    const legend = [...new Map(hours.map((h) => [h.str("genre"), h])).values()].slice(0, 6)
    return (
      <Card palette={P.chalk}>
        <Label>Mood by hour</Label>
        <Title className="mt-2">{title}</Title>
        <div className="mt-auto pt-4">
          <DotBars values={hours.map((h) => h.num("plays"))} rows={16} bar={3} ink={P.chalk.ink} dim={P.chalk.dim} colors={colours} />
          <Axis labels={hours.map((h) => { const n = h.num("hour"); return String(n > 12 ? n - 12 : n) })} />
        </div>
        <Rise delay={0.9} className="mt-5">
          <Legend items={legend.map((h) => ({ label: h.str("genre"), value: clock(h.num("hour")), color: lookFor(h.str("genre")).palette.ink }))} />
        </Rise>
      </Card>
    )
  },

  weekdays: ({ d, say }) => {
    const counts = d.numbers("counts")
    const top = d.num("top")
    const bottom = d.num("bottom")
    const lift = Math.round(d.num("lift") * 100)
    const days = d.bool("weekend") ? 7 : 5
    const label = top === 4 ? "Friday energy" : top === 0 ? say("Monday, full steam", "Monday energy") : `${WEEKDAYS[top]} energy`
    return (
      <Card palette={P.coral}>
        <Label className="text-white/80">{label}</Label>
        <div className="mt-6 w-[min(64%,40cqh)]"><DotText text={`+${lift}%`} ink={P.coral.ink} dim={P.coral.dim} pad={0} /></div>
        <Rise delay={0.6}>
          <Body>{WEEKDAYS[top]}s play {lift}% more than {WEEKDAYS[bottom]}s. {say(`${WEEKDAYS[bottom]} is the quiet one.`, `Go easy on ${WEEKDAYS[bottom]}.`)}</Body>
        </Rise>
        <div className="mt-auto pt-4">
          <DotBars values={counts.slice(0, days)} rows={14} bar={5} gap={2} ink={P.coral.ink} dim={P.coral.dim} accent="#ffffff" highlight={[top]} />
          <Axis labels={WEEKDAYS.slice(0, days).map((w) => w.slice(0, 3))} highlight={[top]} />
        </div>
      </Card>
    )
  },

  "busiest-day": ({ d, say }) => {
    const ratio = d.num("ratio")
    let remark = ""
    if (ratio >= 1.8) remark = say(" Did anyone do any work?", " Productivity: questionable.")
    else if (ratio >= 1.4) remark = say(" A busy one.", " The speakers earned their keep.")
    return (
      <Card palette={P.gold} panel={look("pulse", P.gold, 2, 126)} energy={0.4}>
        <Label className="text-white/80">Busiest day</Label>
        <div className="my-auto"><DotText text={ledNumber(d.num("plays"))} ink={P.gold.ink} dim={P.gold.dim} /></div>
        <Rise delay={0.8}>
          <Title>{longDay(d.str("day"))}</Title>
          <Body>{count(d.num("plays"), "track")}. A normal day is about {d.num("typical")}.{remark}</Body>
        </Rise>
      </Card>
    )
  },

  loudest: ({ d }) => {
    const t = track(d.obj("track"))
    const volume = Math.round(d.num("volume"))
    const at = d.num("at")
    const by = d.str("by")
    const requester = d.str("requestedBy")
    let who = ""
    if (by && by === requester) who = ` ${by} requested it and turned it up.`
    else if (by && requester) who = ` ${requester} requested it. ${by} turned it up.`
    else if (by) who = ` ${by} turned it up.`
    const level = volume / 100 * 30
    return (
      <Card palette={P.rose} image={t.art || undefined}>
        <Label className="text-white/80">Loudest moment</Label>
        {!t.art && <div className="my-auto" style={{ width: ledWidth(`${volume}%`) }}><DotText text={`${volume}%`} ink={P.rose.ink} dim={P.rose.dim} pad={0} /></div>}
        <div className={t.art ? "mt-auto" : undefined}>
          <DotField cols={30} rows={3} ink="#fff" dim={P.rose.dim}
            at={(col, row, time) => {
              const lit = level * grow(time, 0.3, 1.2) + Math.sin(time * 9 + row) * 0.6
              if (col >= lit) return 0
              return col < 18 ? "#9EE0A8" : col < 24 ? "#F2C46B" : "#FF6B5A"
            }} />
          <div className="mt-2 flex justify-between text-xs text-white/50"><span>0</span><span>{volume}%</span><span>100</span></div>
        </div>
        <Rise delay={0.8} className="mt-6">
          <Title className="line-clamp-3">{t.title}, at {volume}%</Title>
          <Body>{t.artist}, {timeOf(at)} on {longDay(dayOf(at))}.{who}</Body>
        </Rise>
      </Card>
    )
  },

  "longest-run": ({ d, say }) => {
    const timeline = d.list("timeline")
    return (
      <Card palette={P.lime}>
        <Label>Longest run without silence</Label>
        <Title className="mt-2">{longDuration(d.num("seconds"))}</Title>
        <Body>{longDay(dayOf(d.num("start")))}, {timeOf(d.num("start"))} to {timeOf(d.num("end"))}. {count(d.num("tracks"), "track")}, {say("not one gap.", "no breathers.")}</Body>
        <div className="mt-auto pt-4">
          <div className="grid grid-cols-[3rem_minmax(0,1fr)] items-center gap-x-2 gap-y-2.5">
            {timeline.map((row, i) => {
              const slots = row.str("slots")
              const run = row.bool("run")
              return (
                <div key={row.str("day")} className="contents">
                  <span className={cn("truncate text-xs", run ? "text-white" : "text-white/45")}>{shortDay(row.str("day"))}</span>
                  <DotField cols={30} rows={2} ink={P.lime.ink} dim={P.lime.dim} glow={run}
                    at={(col, _row, t) => {
                      if (col / 30 > grow(t, 0.2 + i * 0.12, 1.2)) return 0
                      if (slots[col * 2] !== "1" && slots[col * 2 + 1] !== "1") return 0
                      return run ? "#ffffff" : 1
                    }} />
                </div>
              )
            })}
          </div>
          <div className="mt-2 ml-[3.5rem] flex justify-between text-xs text-white/45"><span>8am</span><span>1pm</span><span>6pm</span></div>
        </div>
      </Card>
    )
  },

  // ── Behind the speakers ──────────────────────────────────────────────────
  finished: ({ d, say }) => {
    const share = d.num("share")
    let title: string
    if (share >= 0.9) title = say("Almost everything played to the end", "Nearly nothing got cut short")
    else if (share >= 0.5) title = `${fraction(share)} tracks made it all the way`
    else title = say("Most tracks never made it to the end", `A restless ${room()}`)
    return (
      <Card palette={P.teal}>
        <Label>Played to the end</Label>
        <div className="relative mx-auto mt-8 w-[min(80%,42cqh)]">
          <DotRing share={share} ink={P.teal.ink} dim={P.teal.dim} />
          <div className="absolute inset-0 grid place-items-center"><span className="font-heading text-[clamp(2.5rem,8cqh,3.75rem)] tabular-nums">{percent(share)}</span></div>
        </div>
        <Rise delay={1} className="mt-auto">
          <Title>{title}</Title>
          <Body>Average listen: {minutesSeconds(d.num("averageListen"))}.</Body>
        </Rise>
      </Card>
    )
  },

  "most-skipped": ({ d, say }) => {
    const top = d.obj("track")
    const skipper = d.obj("skipper")
    const t = track(top.obj("track"))
    const hasTrack = d.has("track")
    return (
      <Card palette={P.magenta}>
        <Label>Most skipped</Label>
        {hasTrack ? (
          <>
            <Rise delay={0.1} className="relative mt-6 h-[30cqh]">
              <Cover src={t.art} title={t.title} className="absolute top-0 left-[6%] w-[min(58%,28cqh)] -rotate-6 opacity-40 grayscale" />
              <Cover src={t.art} title={t.title} className="absolute top-3 right-[6%] w-[min(58%,28cqh)] rotate-3" />
            </Rise>
            <Rise delay={0.35}>
              <Title className="line-clamp-2">{t.title}</Title>
              <Body>
                Skipped {top.num("skips")} times, on average {minutesSeconds(top.num("after"))} in.
                {top.num("requested") > top.num("skips") ? ` Requested ${top.num("requested")} times. ${say("Someone keeps trying.", "Persistence noted.")}` : ""}
              </Body>
            </Rise>
          </>
        ) : (
          <>
            <div className="my-auto"><DotText text={String(d.num("skips"))} ink={P.magenta.ink} dim={P.magenta.dim} /></div>
            <Rise delay={0.35} className="mb-6">
              <Title>{d.num("share") < 0.02 ? say("Hardly anything got skipped", `A patient ${room()}`) : `${count(d.num("skips"), "skip")}, spread around`}</Title>
            </Rise>
          </>
        )}
        <Rise delay={0.6} className="mt-auto grid grid-cols-2 gap-3 border-t border-white/12 pt-5">
          <Stat value={percent(d.num("share"))} label="of tracks skipped" />
          {d.has("skipper") ? <Stat value={skipper.str("name")} label={`most skips, ${skipper.num("skips")}`} /> : <Stat value={d.num("skips")} label="skips" />}
        </Rise>
      </Card>
    )
  },

  vibes: ({ d }) => {
    const vibes = d.list("vibes")
    const curator = d.obj("curator")
    return (
      <Card palette={P.chalk}>
        <Label>Vibes</Label>
        <Title className="mt-2">{duration(d.num("seconds"))} on vibes</Title>
        <Body className="mt-1.5">
          {vibes[0] && `${vibes[0].str("name")} kept the ${room()} going for ${duration(vibes[0].num("seconds"))} of them.`}
          {d.has("curator") && ` ${curator.str("name")} picked the most.`}
        </Body>
        <div className="mt-auto grid grid-cols-2 gap-3 pt-4 [&_button]:h-[clamp(5rem,14cqh,7rem)]">
          {vibes.map((v, i) => (
            <Rise key={v.str("name")} delay={0.2 + i * 0.08}>
              <Crate name={v.str("name")} count={v.num("plays")} look={lookFor(v.str("name") === currentTerms().mix ? "mix" : v.str("name"))} onOpen={() => {}} />
            </Rise>
          ))}
        </div>
      </Card>
    )
  },

  origins: ({ d, say }) => {
    const names: Record<string, string> = { request: "Requests", vibe: "Vibes", autoplay: "Autoplay", outside: "From outside" }
    const colours: Record<string, string> = { request: "#ffffff", vibe: VIVID[4], autoplay: VIVID[1], outside: VIVID[6] }
    const parts = d.list("parts").map((p) => ({ origin: p.str("origin"), share: p.num("share") }))
    const unpicked = parts.filter((p) => p.origin === "autoplay" || p.origin === "outside").reduce((sum, p) => sum + p.share, 0)
    const requests = parts.find((p) => p.origin === "request")?.share ?? 0
    const title = unpicked >= 0.05 ? `Nobody picked ${percent(unpicked)} of it` : say(`${percent(requests)} of it was asked for`, `Requests ran ${percent(requests)} of the show`)
    return (
      <Card palette={P.sky}>
        <Label>Who chose the music</Label>
        <Title className="mt-2">{title}</Title>
        {d.has("autoplayHour") && <Body>Autoplay filled the gaps when the queue ran dry. Mostly after {clock(d.num("autoplayHour"))}.</Body>}
        <div className="mt-auto pt-4"><Waffle parts={parts.map((p) => ({ value: p.share, color: colours[p.origin] ?? "#fff" }))} cols={20} rows={10} dim={P.sky.dim} /></div>
        <Rise delay={1} className="mt-5"><Legend items={parts.map((p) => ({ label: names[p.origin] ?? p.origin, value: percent(p.share), color: colours[p.origin] ?? "#fff" }))} /></Rise>
      </Card>
    )
  },

  takeovers: ({ d, say }) => {
    const n = d.num("count")
    return (
      <Card palette={P.magenta} panel={look("checker", P.magenta, 9, 118)} energy={0.55}>
        <Label className="text-white/80">Speaker takeovers</Label>
        <div className="my-auto" style={{ width: ledWidth(String(n)) }}><DotText text={String(n)} ink={P.magenta.ink} dim={P.magenta.dim} pad={0} /></div>
        <Rise delay={0.7}>
          <Title>{n === 1 ? "time" : "times"} a phone grabbed the speaker</Title>
          <Body>
            {d.num("seconds") > 0 ? `${duration(d.num("seconds"))} of music from outside Fair Play.` : say("Fair Play got it back.", "Order was restored.")}
            {d.has("weekday") && ` ${WEEKDAYS[d.num("weekday")]}s, mostly.`}
          </Body>
        </Rise>
      </Card>
    )
  },

  "on-repeat": ({ d, say }) => {
    const t = track(d.obj("track"))
    return (
      <Card palette={P.coral}>
        <Label>On repeat</Label>
        <Rise delay={0.1} className="mt-4 flex items-end gap-4">
          <Art src={t.art || undefined} title={t.title} className="size-28 rounded-xl shadow-[0_20px_40px_-16px_rgb(0_0_0/0.9)]" />
          <div className="grid min-w-0 gap-1 pb-1">
            <p className="line-clamp-2 font-heading text-2xl leading-tight">{t.title}</p>
            <p className="truncate text-sm text-white/60">{t.artist}</p>
          </div>
        </Rise>
        <div className="my-auto" style={{ width: ledWidth(`${d.num("days")}X`) }}><DotText text={`${d.num("days")}X`} ink={P.coral.ink} dim={P.coral.dim} pad={0} delay={0.4} /></div>
        <Rise delay={0.6}>
          <Title>{d.num("days")} days running</Title>
          <Body>{shortDay(d.str("from"))} to {shortDay(d.str("to"))}. {say("Nobody complained.", "No objections were raised.", "It grew on people.")}</Body>
        </Rise>
      </Card>
    )
  },

  comeback: ({ d, say }) => {
    const t = track(d.obj("track"))
    const days = d.num("days")
    const by = d.str("by")
    const when = shortDay(dayOf(d.num("at")))
    const body = d.bool("everFirst")
      ? `The ${room()}’s first ever track, ${by ? `requested again by ${by}` : "back again"} on ${when}.`
      : `${t.artist}. ${by ? `${by} brought it back` : "Back"} on ${when}. ${say("Welcome home.", "Missed it?")}`
    return (
      <Card palette={P.coral} image={t.art || undefined}>
        <Label className="text-white/80">The comeback</Label>
        <div className="mt-auto" style={{ width: ledWidth(`${days}D`) }}><DotText text={`${days}D`} ink={P.coral.ink} dim={P.coral.dim} pad={0} /></div>
        <Rise delay={0.6} className="mt-4">
          <Title>{t.title} came back after {count(days, "day")}</Title>
          <Body>{body}</Body>
        </Rise>
      </Card>
    )
  },

  "most-liked": ({ d }) => {
    const t = track(d.obj("track"))
    return (
      <Card palette={P.rose}>
        <Label>Most liked</Label>
        <Rise delay={0.1} className="mt-5"><Cover src={t.art} title={t.title} className="w-[min(54%,32cqh)]" /></Rise>
        <Rise delay={0.25} className="mt-5">
          <Title className="line-clamp-3">{t.title}, {count(d.num("likes"), "heart")}</Title>
          <Body className="mt-1">{t.artist}</Body>
        </Rise>
        <div className="mt-5">
          <Ranked palette={P.rose} items={d.list("runnersUp").map((r) => {
            const rt = track(r.obj("track"))
            return { name: rt.title, sub: rt.artist, value: r.num("likes"), art: rt.art }
          })} />
        </div>
        {d.num("unliked") > 0 && (
          <Rise delay={0.7} className="mt-auto pt-4"><Note>{count(d.num("unliked"), "like was", "likes were")} taken back.</Note></Rise>
        )}
      </Card>
    )
  },

  sources: ({ d, say }) => {
    const parts = d.list("parts").map((p, i) => ({ service: p.str("service"), share: p.num("share"), color: VIVID[[4, 1, 3, 6][i] ?? 7] }))
    const close = parts.length > 1 && parts[0].share - parts[1].share < 0.1
    const name = parts[0] ? sourceName(parts[0].service) : ""
    const failedMost = d.obj("failedMost")
    return (
      <Card palette={P.chalk}>
        <Label>Where it came from</Label>
        <Title className="mt-2">{close ? `${name}, by a nose` : say(`Mostly ${name}`, `${name} did the heavy lifting`)}</Title>
        <div className="mx-auto my-auto w-[min(70%,36cqh)] py-4"><Waffle parts={parts.map((p) => ({ value: p.share, color: p.color }))} dim={P.chalk.dim} /></div>
        <Rise delay={1}>
          <Legend items={parts.map((p) => ({ label: sourceName(p.service), value: percent(p.share), color: p.color, icon: p.service }))} />
          {d.num("failed") > 0 && (
            <Note className="mt-4">
              {count(d.num("failed"), "track")} refused to play.
              {failedMost.num("count") > 1 && failedMost.str("service") !== "unknown" && ` ${failedMost.num("count")} of them were ${sourceName(failedMost.str("service"))}’s.`}
            </Note>
          )}
        </Rise>
      </Card>
    )
  },

  library: ({ d, say }) => {
    const series = d.numbers("series")
    const adder = d.obj("topAdder")
    const growth = d.num("before") > 0 ? d.num("added") / d.num("before") : 0
    return (
      <Card palette={P.moss}>
        <Label>The library</Label>
        <Title className="mt-2">Grew by {count(d.num("added"), "track")}</Title>
        <Body>
          {d.has("topAdder") && `${adder.str("name")} added ${adder.num("count") === d.num("added") ? "every one" : `${adder.num("count")} of them`}.`}
          {growth >= 9 ? ` It started with ${count(d.num("before"), "track")}.`
            : growth >= 2 ? ` ${Math.round(growth + 1)} times the size it was.`
            : growth >= 1 ? ` ${say("It more than doubled.", "Twice the size it was, and then some.")}`
            : ` ${d.num("size").toLocaleString()} tracks now.`}
        </Body>
        <div className="my-auto" style={{ width: ledWidth(`+${d.num("added")}`) }}>
          <DotText text={`+${d.num("added")}`} ink={P.moss.ink} dim={P.moss.dim} pad={0} />
        </div>
        <div className="pt-4">
          <DotBars values={series} rows={16} bar={series.length > 20 ? 1 : 2} gap={1} ink={P.moss.ink} dim={P.moss.dim} accent="#ffffff" highlight={[series.length - 1]} />
        </div>
      </Card>
    )
  },

  // ── The people ───────────────────────────────────────────────────────────
  listeners: ({ d }) => {
    const people = d.list("listeners")
    const kinds: Record<string, { what: string; detail: (p: Reader) => string; look: Look }> = {
      explorer: { what: "The explorer", look: look("orbit", P.teal, 4),
        detail: (p) => `${p.num("artists")} artists in ${p.num("requests")} requests. Nobody digs deeper.` },
      devotee: { what: "The devotee", look: look("swirl", P.violet, 8, 112),
        detail: (p) => p.num("officePlays") === p.num("plays")
          ? `Every one of the ${room()}’s ${p.num("plays")} ${p.str("artist")} plays.`
          : `${p.num("plays")} of the ${room()}’s ${p.num("officePlays")} ${p.str("artist")} plays.` },
      specialist: { what: `Head of ${people.find((p) => p.str("kind") === "specialist")?.str("artist") ?? ""}`, look: look("wave", P.magenta, 13),
        detail: (p) => `${count(p.num("plays"), "play")}. Nobody else asked for one.` },
    }
    return (
      <Card palette={P.chalk}>
        <Label>{people.length === 3 ? "Three" : "Two"} kinds of listener</Label>
        <div className="mt-6 grid flex-1 gap-3" style={{ gridTemplateRows: `repeat(${people.length}, minmax(0, 1fr))` }}>
          {people.map((person, i) => {
            const kind = kinds[person.str("kind")]
            if (!kind) return null
            return (
              <Rise key={person.str("kind")} delay={0.1 + i * 0.12} className="relative isolate flex flex-col justify-center overflow-hidden rounded-2xl p-4">
                <LedMatrix look={kind.look} energy={0.5} cols={30} className="absolute inset-0 -z-2 size-full" />
                <span className="absolute inset-0 -z-1 bg-black/55" />
                <p className="truncate text-sm text-white/70">{kind.what}</p>
                <p className="truncate font-heading text-[1.75rem] leading-tight">{person.str("name")}</p>
                <p className="mt-1 line-clamp-2 text-sm text-white/80">{kind.detail(person)}</p>
              </Rise>
            )
          })}
        </div>
      </Card>
    )
  },

  "crowd-pleaser": ({ d, say }) => {
    const t = d.has("track") ? track(d.obj("track")) : null
    return (
      <Card palette={P.peach}>
        <Label>Crowd pleaser</Label>
        <div className="mt-5 grid grid-cols-2 gap-2">
          {d.strings("art").slice(0, 4).map((src, i) => (
            <Rise key={src} delay={0.06 * i}><Art src={src} title="" className="aspect-square w-full rounded-xl" /></Rise>
          ))}
        </div>
        <Rise delay={0.4} className="mt-auto pt-4">
          <Title className="text-[clamp(2.25rem,6cqh,3rem)]">{d.str("name")}</Title>
          <Body>
            {count(d.num("likes"), "heart")} from {count(d.num("requests"), "request")}, the best hit rate in the {room()}.
            {t && ` ${t.title} ${say("did the heavy lifting.", "carried it.")}`}
          </Body>
        </Rise>
      </Card>
    )
  },

  trendsetter: ({ d, say }) => {
    const followers = d.list("followers")
    const start = d.num("at")
    const end = Math.max(start + 86400, ...followers.map((f) => f.num("at")))
    const span = Math.ceil((end - start) / 86400)
    const rows = [{ name: d.str("name"), at: start, leader: true }, ...followers.map((f) => ({ name: f.str("name"), at: f.num("at"), leader: false }))]
    return (
      <Card palette={P.violet}>
        <Label>Trendsetter</Label>
        <Title className="mt-2">{d.str("name")} played {d.str("artist")} first</Title>
        <Body>{shortDay(dayOf(start))}. Within {span <= 7 ? say("a week", `${span} days`) : `${span} days`}, {followers.length} other people were asking for them too.</Body>
        <div className="mt-auto pt-4">
          <div className="grid grid-cols-[4.5rem_minmax(0,1fr)] items-center gap-x-3 gap-y-3">
            {rows.map((row, i) => {
              const col = Math.round(((row.at - start) / (end - start)) * 20)
              return (
                <div key={`${row.name}-${i}`} className="contents">
                  <span className={cn("truncate text-sm", row.leader ? "text-white" : "text-white/55")}>{row.name}</span>
                  <DotField cols={21} rows={1} ink={P.violet.ink} dim={P.violet.dim}
                    at={(c, _r, t) => {
                      if (c < col || c / 21 > grow(t, 0.3 + i * 0.15, 1.2)) return 0
                      if (c === col) return row.leader ? "#ffffff" : 2
                      return 1
                    }} />
                </div>
              )
            })}
          </div>
          <div className="mt-2 ml-[5.25rem] flex justify-between text-xs text-white/45"><span>{shortDay(dayOf(start))}</span><span>{shortDay(dayOf(end))}</span></div>
        </div>
      </Card>
    )
  },

  twins: ({ d, say }) => {
    const apart = d.obj("apart")
    const artists = d.strings("artists")
    return (
      <Card palette={P.cyan}>
        <Label>Taste twins</Label>
        <div className="mt-8"><DotVenn a={P.rose.ink} b={P.cyan.ink} overlap={Math.min(0.8, 0.15 + d.num("overlap") * 0.6)} dim={P.cyan.dim} /></div>
        <div className="mt-3 flex justify-between gap-4 text-sm">
          <span className="truncate" style={{ color: P.rose.ink }}>{d.str("a")}</span>
          <span className="truncate text-right" style={{ color: P.cyan.ink }}>{d.str("b")}</span>
        </div>
        <Rise delay={1} className="mt-auto pt-4">
          <Title>{percent(d.num("overlap"))} of their artists in common</Title>
          <Body>
            {say(`The closest match in the ${room()}.`, "Separated at birth, possibly.")}
            {artists.length > 0 && ` Both play ${and(artists)}.`}
            {d.has("apart") && ` Meanwhile ${apart.str("a")} and ${apart.str("b")} share none at all.`}
          </Body>
        </Rise>
      </Card>
    )
  },

  coincidences: ({ d, say }) => {
    const items = d.list("items")
    const lines = items.map((item) => {
      const t = track(item.obj("track"))
      switch (item.str("kind")) {
        case "jinx": {
          const minutes = item.num("minutes")
          return { name: "Jinx", line: `${item.str("a")} and ${item.str("b")} both asked for ${t.title}, ${minutes < 1 ? "within the same minute" : `${count(minutes, "minute")} apart`}.`, art: t.art }
        }
        case "relay":
          return { name: "Relay", line: `${and(item.strings("people"))} played ${item.str("artist")} back to back${item.strings("people").length > 2 ? " to back" : ""}. Nobody planned it.`, art: item.str("art") }
        case "echo":
          return { name: "Echo", line: `${t.title} came round again exactly a week later, to the hour.`, art: t.art }
        default:
          return null
      }
    }).filter((line) => line !== null)
    return (
      <Card palette={P.ice} panel={look("scan", P.ice, 17, 100)} led="top" energy={0.35}>
        <Label>{say("Coincidence? Probably.", "Great minds")}</Label>
        <div className="mt-auto grid gap-4">
          {lines.map((item, i) => (
            <Rise key={item.name} delay={0.3 + i * 0.15} className="grid grid-cols-[3.5rem_minmax(0,1fr)] items-start gap-4">
              <Art src={item.art || undefined} title={item.name} className="size-14 rounded-xl" />
              <div className="min-w-0">
                <p className="font-heading text-xl leading-tight">{item.name}</p>
                <p className="mt-1 text-sm text-pretty text-white/75">{item.line}</p>
              </div>
            </Rise>
          ))}
        </div>
      </Card>
    )
  },

  badges: ({ d, deck }) => {
    const names: Record<string, [string, (b: Reader) => string]> = {
      "early-bird": ["Early Bird", (b) => `First request ${count(b.num("count"), "time")}`],
      "closing-time": ["Closing Time", (b) => `Last request ${count(b.num("count"), "time")}`],
      "skip-happy": ["Skip Happy", (b) => count(b.num("count"), "skip")],
      "vibe-curator": ["Vibe Curator", (b) => `${duration(b.num("seconds"))} of vibes`],
      "volume-dj": ["Hand on the Dial", (b) => count(b.num("count"), "volume change")],
      "big-heart": ["Big Heart", (b) => count(b.num("count"), "like") + " given"],
    }
    const badges = d.list("badges").filter((b) => names[b.str("badge")])
    const looks = looksFor(badges.map((b) => b.str("badge")))
    return (
      <Card palette={P.chalk}>
        <Label>This {periodWord(deck.days)}’s badges</Label>
        <div className="mt-5 grid flex-1 grid-cols-2 gap-2.5" style={{ gridAutoRows: "minmax(0, 1fr)" }}>
          {badges.map((badge, i) => {
            const [name, why] = names[badge.str("badge")]
            return (
              <Rise key={badge.str("badge")} delay={0.05 * i} className="relative isolate flex flex-col justify-end overflow-hidden rounded-xl p-3">
                <LedMatrix look={looks[i]} energy={0.4} cols={16} className="absolute inset-0 -z-2 size-full" />
                <span className="absolute inset-0 -z-1 bg-black/55" />
                <p className="font-heading text-[1.0625rem] leading-tight">{name}</p>
                <p className="truncate text-xs text-white/80">{badge.str("name")}</p>
                <p className="truncate text-xs text-white/55">{why(badge)}</p>
              </Rise>
            )
          })}
        </div>
      </Card>
    )
  },

  // ── You ──────────────────────────────────────────────────────────────────
  you: ({ d, deck, say }) => {
    const rank = d.num("rank")
    let standing: string
    if (rank === 1) standing = say("Nobody played more.", `Top of the ${room()}.`)
    else if (rank === 2) standing = `Second only to ${d.str("ahead")}.`
    else standing = `Number ${rank} of ${d.num("of")}.`
    return (
      <Card palette={P.violet} panel={look("swirl", P.violet, 31, 100)} energy={0.3}>
        <Label className="text-white/80">{d.str("name")}, your {periodWord(deck.days)}</Label>
        <div className="my-auto"><DotText text={percent(d.num("share"))} ink={P.violet.ink} dim={P.violet.dim} /></div>
        <Rise delay={0.7}>
          <Title>of everything the {room()} heard</Title>
          <Body>{count(d.num("requests"), "request")}, {duration(d.num("heard"))} of airtime. {standing}</Body>
        </Rise>
      </Card>
    )
  },

  "you-tops": ({ d }) => {
    const artist = d.obj("topArtist")
    const top = d.obj("topTrack")
    const t = track(top.obj("track"))
    const rows = [
      { label: "Top artist", value: artist.str("name"), art: artist.str("art") },
      { label: "Top track", value: t.title, art: t.art },
      ...(d.str("topGenre") ? [{ label: "Top genre", value: d.str("topGenre"), art: "" }] : []),
      ...(d.has("twin") ? [{ label: "Taste twin", value: d.obj("twin").str("name"), art: "" }] : []),
    ]
    return (
      <Card palette={P.chalk}>
        <Label>{d.str("name")}, at a glance</Label>
        <div className="mt-6 grid gap-5">
          {rows.map((row, i) => (
            <Rise key={row.label} delay={0.08 * i} className="flex min-w-0 items-center gap-4">
              <Art src={row.art || undefined} title={row.value} className="size-14 rounded-xl text-xl" />
              <div className="min-w-0">
                <p className="text-sm text-white/55">{row.label}</p>
                <p className="truncate font-heading text-xl">{row.value}</p>
              </div>
            </Rise>
          ))}
        </div>
        <Rise delay={0.5} className="mt-auto grid grid-cols-3 gap-3 border-t border-white/12 pt-5">
          <Stat value={d.num("artists").toLocaleString()} label="artists" />
          <Stat value={percent(d.num("skipped"))} label="skipped" />
          <Stat value={d.num("likesGiven").toLocaleString()} label="hearts given" />
        </Rise>
      </Card>
    )
  },

  // ── Wrap ─────────────────────────────────────────────────────────────────
  wrap: ({ d, deck }) => {
    const stats: [string, string][] = [
      [duration(d.num("heard")).replace(/ hours?$/, "h").replace(/ minutes?$/, "m"), "of music"],
      [d.num("tracks").toLocaleString(), "tracks"],
    ]
    if (d.str("topArtist")) stats.push([d.str("topArtist"), "top artist"])
    if (d.str("busiestDay")) stats.push([shortDay(d.str("busiestDay")), "busiest day"])
    if (d.str("topVibe")) stats.push([d.str("topVibe"), "top vibe"])
    stats.push([percent(d.num("finished")), "played to the end"])
    return (
      <Card palette={P.amber} panel={look("mosaic", P.chalk, 5)} led="top" energy={0.6}>
        <div className="w-[min(78%,44cqh)]"><DotText text={rangeLed(deck.from, deck.to)} ink={P.amber.ink} dim={P.amber.dim} pad={0} /></div>
        <Rise delay={0.6} className="mt-auto grid grid-cols-2 gap-x-4 gap-y-5">
          {stats.slice(0, 6).map(([value, label]) => <Stat key={label} value={value} label={label} />)}
        </Rise>
        <Rise delay={0.9} className="mt-7"><Note>That’s a wrap. See you next time.</Note></Rise>
      </Card>
    )
  },
}
