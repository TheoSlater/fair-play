/**
 * Pick a vibe: a full-screen overlay over the blurred app, with an endless
 * hand of genre cards, each a live LED panel. The whole app wears the colours
 * of the card in hand. Drag, scroll or use the arrow keys to move through the
 * hand; it springs to the nearest card and never runs out. Clicking a card
 * brings it to the middle; clicking the middle card carries it to its details.
 *
 * Wide screens lay the hand out flat and sideways; phones run the same hand
 * down the screen, its cards turned landscape.
 *
 * No card ever changes its place in the stack while it overlaps another: the
 * front card keeps a full card's room either side, and cards only change
 * order there, where nothing overlaps.
 */
import { Dialog } from "@base-ui/react/dialog"
import { ArrowLeftIcon, PlayIcon, SlidersHorizontalIcon, XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import {
  animate, m, useMotionValue, useMotionValueEvent, useReducedMotionConfig, useSpring, useTransform,
  type AnimationPlaybackControls, type MotionValue,
} from "motion/react"
import {
  useCallback, useEffect, useLayoutEffect, useMemo, useRef, useState,
  type KeyboardEvent, type PointerEvent, type ReactNode, type RefObject,
} from "react"
import { Button } from "@/components/ui/button"
import { useLatched } from "@/hooks/use-latched"
import { useMediaQuery } from "@/hooks/use-media-query"
import { useSettings } from "@/providers/settings"
import type { Theme } from "@/lib/theme/generate"
import { LedMatrix } from "./LedMatrix"
import { lookKey, looksFor, type Look } from "./led"
import { themeForLook } from "./theme"
import { VibePalette } from "./VibePalette"
import type { Vibe } from "@/lib/api/types"

/** When a chosen vibe would start, given what the speakers are doing. */
export type VibeTiming = "now" | "after-track" | "when-clear"

interface VibePickerProps {
  open: boolean
  onOpenChange: (open: boolean) => void
  /** Null while loading. */
  vibes: Vibe[] | null
  timing: VibeTiming
  /** Why a vibe can't start right now, if it can't. */
  blocked: string | null
  busy: boolean
  /** Resolves true once the vibe is chosen; the picker then closes. */
  onPick: (vibe: Vibe) => Promise<boolean>
  /** Opens Vibe Studio, when vibes can be built there. */
  onStudio?: () => void
}

const NO_VIBES: Vibe[] = []

export function VibePicker({ open, onOpenChange, vibes: loaded, timing, blocked, busy, onPick, onStudio }: VibePickerProps) {
  const vibes = loaded ?? NO_VIBES
  const [selected, setSelected] = useState<number | null>(null)
  const title = useRef<HTMLHeadingElement>(null)
  const close = useRef<SVGSVGElement>(null)
  const { settings } = useSettings()
  const wide = useMediaQuery("(min-width: 48rem)")
  const looks = useMemo(() => looksFor(vibes.map(lookKey)), [vibes])

  const themes = useMemo(() => settings.artworkColours ? looks.map(themeForLook) : [], [settings.artworkColours, looks])

  return (
    <Dialog.Root
      open={open}
      onOpenChange={(next, details) => {
        // Escape steps back out of a chosen vibe before it closes the picker.
        if (!next && details.reason === "escape-key" && selected !== null) {
          details.cancel()
          setSelected(null)
          return
        }
        onOpenChange(next)
      }}
      onOpenChangeComplete={(isOpen) => { if (!isOpen) setSelected(null) }}
    >
      <Dialog.Portal>
        <Dialog.Backdrop className="fixed inset-0 z-50 bg-black/30 backdrop-blur-[28px] backdrop-saturate-150 transition-opacity duration-300 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none" />
        <Dialog.Popup data-vibe-picker className="fixed inset-0 z-50 overflow-hidden outline-none transition-opacity duration-300 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none">
          <Dialog.Title ref={title} className="absolute top-[max(1.25rem,env(safe-area-inset-top))] left-6 z-60 font-heading text-2xl sm:left-10">Pick a vibe</Dialog.Title>
          {onStudio && (
            <Button variant="glass" size="lg" onClick={onStudio} className="absolute top-[max(1rem,env(safe-area-inset-top))] right-16 z-60 h-10 sm:right-20">
              <SlidersHorizontalIcon data-icon="inline-start" aria-hidden="true" />Studio
            </Button>
          )}
          <Dialog.Close render={<Button variant="glass" size="icon-lg" className="absolute top-[max(1rem,env(safe-area-inset-top))] right-4 z-60 sm:right-8" />}>
            <XIcon ref={close} aria-hidden="true" />
            <span className="sr-only">Close</span>
          </Dialog.Close>
          {loaded && vibes.length === 0 && (
            <p className="absolute inset-0 flex items-center justify-center px-6 text-center text-muted-foreground">Nothing in the library can play yet.</p>
          )}
          {/* Remounted when the vibes arrive, so the hand deals in with them. */}
          {vibes.length > 0 && (
            <Hand key={`${wide ? "row" : "column"}-${vibes.length}`} shape={wide ? "row" : "column"} vibes={vibes} looks={looks}
              selected={selected} onSelect={setSelected} themes={themes} title={title} close={close} timing={timing} blocked={blocked} busy={busy}
              onPick={(vibe) => { void onPick(vibe).then((done) => { if (done) onOpenChange(false) }) }} />
          )}
        </Dialog.Popup>
      </Dialog.Portal>
    </Dialog.Root>
  )
}

// ── Geometry ────────────────────────────────────────────────────────────────

/** The hand runs sideways on wide screens and down the screen on phones. */
type Shape = "row" | "column"
type Point = { x: number; y: number }

interface Pose {
  x: number
  y: number
  z: number
  scale: number
  opacity: number
  /** Darkening for cards away from the front, 0..1. */
  shade: number
  /** How much the name shows at the card's leading and trailing edges. */
  lead: number
  trail: number
}

interface Layout {
  cardW: number
  cardH: number
  /** Where the front card's centre sits, as shares of the stage. */
  centre: Point
  /** Drag distance that moves the hand by one card. */
  travel: number
  overlap: number
  axis: "x" | "y"
  pose: (d: number) => Pose
}

const clamp = (value: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, value))
const mod = (value: number, n: number) => ((value % n) + n) % n
/** A card's offset from the front of an endless hand, in -n/2..n/2. */
const wrap = (d: number, n: number) => mod(d + n / 2, n) - n / 2

function layoutFor(shape: Shape, w: number, h: number): Layout {
  // One hand, laid along a line: sideways on wide screens, down the screen on
  // phones. Cards take most of the height; ones past the edge simply carry on
  // off screen, since the hand never ends.
  const across = shape === "row"
  const length = across ? w : h
  const cardW = across
    ? clamp(Math.min((h * 0.62) / 1.4, w * 0.32), 150, 460)
    : clamp(Math.min(w - 64, (h * 0.5) / 1.4), 160, 420)
  const cardH = cardW * 1.4
  const card = across ? cardW : cardH
  // The first step out from the front eases from a wide spacing to a tight
  // one: neighbours tuck under the front card at rest, but two cards passing
  // through the middle are always a full card apart, so the moment they swap
  // places in the stack they don't overlap.
  const near = (a: number) => a * (1.2 - 0.32 * a) // 0.52 at a half step, 0.88 at one
  const step = clamp((length / 2 - card * 0.88) / 2.2, card * 0.14, card * 0.34)
  return {
    // How far the front card covers its neighbours, at rest.
    overlap: card * (0.5 - 0.88 + (1 - 0.06) / 2),
    cardW, cardH, axis: across ? "x" : "y", travel: card * 0.88, centre: { x: 0.5, y: across ? 0.5 : 0.52 },
    pose: (d) => {
      const a = Math.abs(d)
      const along = Math.sign(d) * (a <= 1 ? card * near(a) : card * 0.88 + (a - 1) * step)
      // Cards fade out as they reach the screen's edge (a mask over the 3D
      // stage would cost a full-screen offscreen surface every frame).
      const at = (across ? 0.5 : 0.52) * length + along
      const edge = clamp((Math.min(at, length - at) + card * 0.2) / (card * 0.2), 0, 1)
      return {
        x: across ? along : 0, y: across ? 0 : along, z: -a * 40,
        scale: 1 - Math.min(a, 1) * 0.06,
        opacity: clamp((4.2 - a) / 0.9, 0, 1) * edge,
        shade: Math.min(0.5, a * 0.16),
        // Names sit where a card shows. Sideways, a card right of the front
        // has its left edge under its neighbour, so its name moves to the top
        // right. Down a phone, a card's far edge is off screen, so its name
        // stays on the near edge, slid clear of the card in front.
        lead: across ? clamp((0.8 - d) / 0.4, 0, 1) : clamp((d + 0.8) / 0.4, 0, 1),
        trail: across ? clamp((d - 0.6) / 0.4, 0, 1) : clamp((-d - 0.6) / 0.4, 0, 1),
      }
    },
  }
}

// ── The hand ────────────────────────────────────────────────────────────────

interface HandProps {
  shape: Shape
  vibes: Vibe[]
  looks: Look[]
  selected: number | null
  onSelect: (index: number | null) => void
  themes: Theme[]
  title: RefObject<HTMLHeadingElement | null>
  close: RefObject<SVGSVGElement | null>
  timing: VibeTiming
  blocked: string | null
  busy: boolean
  onPick: (vibe: Vibe) => void
}

const SPRING = { type: "spring", bounce: 0, duration: 0.6 } as const
/** Release speed is read from this last stretch of a drag, in ms. */
const VELOCITY_WINDOW = 100
/**
 * How far a fling coasts, in seconds of its release speed: a scroll view's
 * coast distance is v·r/(1−r) per ms for deceleration rate r. 0.996 sits
 * between UIKit's "fast" (0.99) and "normal" (0.998), so a flick travels a
 * card or two and a hard one a few.
 */
const PROJECTION = 0.996 / (1 - 0.996) / 1000

function useSize(ref: RefObject<HTMLElement | null>) {
  const [size, setSize] = useState({ w: 0, h: 0 })
  useLayoutEffect(() => {
    const element = ref.current
    if (!element) return
    const observer = new ResizeObserver(([entry]) => setSize({ w: entry.contentRect.width, h: entry.contentRect.height }))
    observer.observe(element)
    return () => observer.disconnect()
  }, [ref])
  return size
}

function Hand({ shape, vibes, looks, selected, onSelect, themes, title, close, timing, blocked, busy, onPick }: HandProps) {
  const still = useReducedMotionConfig() ?? false
  const stage = useRef<HTMLDivElement>(null)
  const slot = useRef<HTMLDivElement>(null)
  const cards = useRef<(HTMLButtonElement | null)[]>([])
  const { w, h } = useSize(stage)
  const n = vibes.length
  const first = vibes.findIndex((vibe) => vibe.mix)
  const progress = useMotionValue(Math.max(0, first))
  const [front, setFront] = useState(Math.max(0, first))
  const frontRef = useRef(front)
  const [hot, setHot] = useState<number | null>(null)
  const spring = useRef<AnimationPlaybackControls | null>(null)
  const drag = useRef<{ at: number; from: number; moved: boolean; card: number | null; samples: { at: number; t: number }[] } | null>(null)
  const wheelTimer = useRef(0)
  const shown = useLatched(selected)
  const picked = selected !== null
  const layout = useMemo(() => layoutFor(shape, w, h), [shape, w, h])

  // The row leans toward the pointer.
  const px = useMotionValue(0)
  const py = useMotionValue(0)
  const rotateY = useTransform(useSpring(px, { bounce: 0, visualDuration: 0.7 }), (v) => v * 4)
  const rotateX = useTransform(useSpring(py, { bounce: 0, visualDuration: 0.7 }), (v) => v * -3)

  useMotionValueEvent(progress, "change", (at) => {
    const nearest = mod(Math.round(at), n)
    if (nearest === frontRef.current) return
    frontRef.current = nearest
    setFront(nearest)
    if (drag.current) navigator.vibrate?.(4)
  })

  /** Springs the hand to a card, the short way round, keeping any fling's speed. */
  const settle = useCallback((card: number, velocity = 0) => {
    spring.current?.stop()
    const at = progress.get()
    const target = Math.round(at + wrap(card - at, n))
    if (still) {
      progress.set(target)
      return
    }
    // Critically damped, carrying the release speed, as native paging does.
    spring.current = animate(progress, target, { type: "spring", bounce: 0, visualDuration: 0.4, velocity })
  }, [n, progress, still])

  const settleNear = useCallback((at: number, velocity = 0) => settle(mod(Math.round(at), n), velocity), [n, settle])

  // Focus goes back to a vibe's card when you leave it, by its back button or Escape.
  const previous = useRef(selected)
  useEffect(() => {
    const from = previous.current
    previous.current = selected
    if (selected !== null) {
      px.set(0)
      py.set(0)
    } else if (from !== null) {
      cards.current[from]?.focus({ preventScroll: true })
    }
  }, [selected, px, py])

  function choose(card: number) {
    if (card === frontRef.current) {
      settle(card)
      setHot(null)
      onSelect(card)
    } else {
      settle(card)
    }
  }

  function down(event: PointerEvent<HTMLDivElement>) {
    if (picked || event.button !== 0) return
    spring.current?.stop()
    const target = (event.target as HTMLElement).closest<HTMLElement>("[data-card]")
    const at = layout.axis === "x" ? event.clientX : event.clientY
    drag.current = { at, from: progress.get(), moved: false, card: target ? Number(target.dataset.card) : null, samples: [{ at, t: event.timeStamp }] }
  }

  function dragged(event: PointerEvent<HTMLDivElement>) {
    const state = drag.current
    if (!state) return
    const at = layout.axis === "x" ? event.clientX : event.clientY
    const delta = at - state.at
    if (!state.moved && Math.abs(delta) > 6) {
      // Past the slop the hand picks up from here, so it doesn't jump to catch up.
      state.moved = true
      state.at = at
      state.from = progress.get()
      try {
        event.currentTarget.setPointerCapture(event.pointerId)
      } catch {
        // The pointer is already gone.
      }
    }
    if (!state.moved) return
    // The hand follows the finger.
    progress.set(state.from - (at - state.at) / layout.travel)
    state.samples.push({ at, t: event.timeStamp })
    while (state.samples.length > 2 && event.timeStamp - state.samples[0].t > VELOCITY_WINDOW) state.samples.shift()
  }

  function up(event: PointerEvent<HTMLDivElement>) {
    const state = drag.current
    drag.current = null
    if (!state) return
    if (!state.moved) {
      if (state.card !== null) choose(state.card)
      return
    }
    // Speed comes only from the last moment of the drag: a finger that
    // stopped before it lifted doesn't fling.
    const at = layout.axis === "x" ? event.clientX : event.clientY
    const recent = [...state.samples, { at, t: event.timeStamp }].filter((sample) => event.timeStamp - sample.t <= VELOCITY_WINDOW)
    const seconds = recent.length > 1 ? (recent[recent.length - 1].t - recent[0].t) / 1000 : 0
    const velocity = seconds > 0.008 ? -(recent[recent.length - 1].at - recent[0].at) / seconds / layout.travel : 0
    // Where a native scroll view would coast to, then the nearest card to that.
    const coast = clamp(velocity * PROJECTION, -3, 3)
    settleNear(progress.get() + coast, velocity)
  }

  // A mouse wheel clicks one card at a time; a trackpad moves the hand with
  // the fingers (and its own momentum), then settles once it goes quiet.
  const stepped = useRef(0)
  const selectedRef = useRef(selected)
  useEffect(() => { selectedRef.current = selected }, [selected])
  const scrolled = useCallback((event: WheelEvent) => {
    event.preventDefault()
    if (selectedRef.current !== null) return
    const delta = Math.abs(event.deltaX) > Math.abs(event.deltaY) ? event.deltaX : event.deltaY
    if (!delta) return
    const notch = event.deltaMode !== 0 || (event.deltaX === 0 && Math.abs(event.deltaY) >= 50 && Number.isInteger(event.deltaY))
    if (notch) {
      if (event.timeStamp - stepped.current < 120) return
      stepped.current = event.timeStamp
      settle(mod(frontRef.current + Math.sign(delta), n))
      return
    }
    spring.current?.stop()
    progress.set(progress.get() + delta / layout.travel)
    window.clearTimeout(wheelTimer.current)
    wheelTimer.current = window.setTimeout(() => settleNear(progress.get()), 90)
  }, [layout.travel, n, progress, settle, settleNear])
  useEffect(() => {
    // Not passive, so a sideways swipe moves the hand instead of going back a page.
    const element = stage.current
    element?.addEventListener("wheel", scrolled, { passive: false })
    return () => element?.removeEventListener("wheel", scrolled)
  }, [scrolled])

  function keyed(event: KeyboardEvent) {
    if (picked) return
    const step = { ArrowLeft: -1, ArrowUp: -1, ArrowRight: 1, ArrowDown: 1 }[event.key]
    if (step === undefined) return
    event.preventDefault()
    const next = mod(frontRef.current + step, n)
    settle(next)
    cards.current[next]?.focus({ preventScroll: true })
  }

  // Where the chosen card lands: the slot beside its details.
  const [place, setPlace] = useState<{ x: number; y: number; scale: number } | null>(null)
  useLayoutEffect(() => {
    const target = slot.current?.getBoundingClientRect()
    const box = stage.current?.getBoundingClientRect()
    if (shown === null || !target || !box) return
    setPlace({
      x: target.left + target.width / 2 - (box.left + box.width * layout.centre.x),
      y: target.top + target.height / 2 - (box.top + box.height * layout.centre.y),
      scale: target.width / layout.cardW,
    })
  }, [shown, layout])

  const origin = `${layout.centre.x * 100}% ${layout.centre.y * 100}%`

  return (
    <>
    {themes.length > 0 && <VibePalette progress={progress} themes={themes} title={title} close={close} />}
    <div ref={stage} role="group" aria-label="Vibes" aria-roledescription="carousel"
      className={cn("absolute inset-0 touch-none overscroll-none select-none", picked && "pointer-events-none")}
      onPointerDown={down} onPointerMove={(event) => {
        dragged(event)
        if (shape === "row" && !still && !picked && event.pointerType === "mouse") {
          px.set((event.clientX / window.innerWidth) * 2 - 1)
          py.set((event.clientY / window.innerHeight) * 2 - 1)
        }
      }}
      onPointerUp={up}
      onPointerCancel={() => { if (drag.current) { drag.current = null; settleNear(progress.get()) } }}
      onPointerLeave={() => { px.set(0); py.set(0) }}
      onKeyDown={keyed}>
      <div className="absolute inset-0"
        style={{ perspective: 1600, perspectiveOrigin: origin }}>
        {/* The whole hand carries the front card to its details. It never takes
            the pointer itself: it sits in the same 3D space as the cards, level
            with the front one and above the rest, so it would win their hit
            tests (and flip with the front card's as the hand tilts). */}
        <m.div className="pointer-events-none absolute inset-0 will-change-transform [transform-style:preserve-3d]"
          style={{ transformOrigin: origin, rotateX: shape === "row" && !still ? rotateX : 0, rotateY: shape === "row" && !still ? rotateY : 0 }}
          animate={picked && place ? { x: place.x, y: place.y, scale: place.scale } : { x: 0, y: 0, scale: 1 }}
          transition={still ? { duration: 0 } : { ...SPRING, delay: picked ? 0.06 : 0 }}>
          {w > 0 && vibes.map((vibe, i) => (
            <HandCard key={vibe.name} index={i} count={n} vibe={vibe} look={looks[i]} layout={layout} progress={progress}
              front={i === front} hot={hot === i} faded={picked && i !== selected} chosen={picked && i === selected}
              still={still} glow={shape === "row"} dealDelay={0.1 + Math.abs(wrap(i - front, n)) * 0.06}
              cardRef={(element) => { cards.current[i] = element }}
              tabIndex={!picked && i === front ? 0 : -1}
              onHover={(over) => { if (shape === "row") setHot((current) => (over ? i : current === i ? null : current)) }}
              onActivate={() => choose(i)} />
          ))}
        </m.div>
      </div>
    </div>

    {/* Outside the stage, which stops taking the pointer once a card is chosen. */}
    <VibeDetails vibe={shown !== null ? vibes[shown] : null} open={picked} wide={shape === "row"} still={still}
      onBack={() => onSelect(null)} onPick={onPick} timing={timing} blocked={blocked} busy={busy}
      slot={<div ref={slot} aria-hidden="true" className={cn("aspect-[1/1.4] shrink-0", shape === "row" ? "h-[min(34rem,64dvh)]" : "h-[min(13rem,26dvh)]")} />} />
    </>
  )
}

interface HandCardProps {
  index: number
  count: number
  vibe: Vibe
  look: Look
  layout: Layout
  progress: MotionValue<number>
  front: boolean
  hot: boolean
  faded: boolean
  chosen: boolean
  still: boolean
  /** Dots wake under the pointer. */
  glow: boolean
  dealDelay: number
  tabIndex: number
  cardRef: (element: HTMLButtonElement | null) => void
  onHover: (over: boolean) => void
  onActivate: () => void
}

/** One card, placed from the hand's position every frame. */
function HandCard(props: HandCardProps) {
  const { index, count, vibe, look, layout, progress, front, hot, faded, chosen, still, glow, dealDelay, tabIndex, cardRef, onHover, onActivate } = props
  const { cardW, cardH, centre, pose } = layout
  const offset = useTransform(progress, (at) => wrap(index - at, count))
  const pointerRef = useRef<Point | null>(null)

  // Dealt in from below when the picker opens.
  const dealt = useMotionValue(still ? 1 : 0)
  // Faded out when another card is chosen, ring and shadow too.
  const presence = useMotionValue(faded ? 0 : 1)
  // A hovered card comes a little closer.
  const lift = useSpring(0, { bounce: 0, visualDuration: 0.35 })
  useEffect(() => {
    if (still) return
    const deal = animate(dealt, 1, { ...SPRING, delay: dealDelay })
    return () => deal.stop()
    // Dealt once, on open.
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [])
  useEffect(() => {
    if (still) return presence.set(faded ? 0 : 1)
    const fade = animate(presence, faded ? 0 : 1, { duration: 0.18, ease: "easeOut" })
    return () => fade.stop()
  }, [faded, still, presence])
  useEffect(() => { lift.set(hot && !faded ? 1 : 0) }, [hot, faded, lift])

  const x = useTransform(() => pose(offset.get()).x * dealt.get())
  const y = useTransform(() => pose(offset.get()).y * dealt.get() + (1 - dealt.get()) * cardH * 1.6)
  const z = useTransform(() => pose(offset.get()).z)
  const lead = useTransform(() => pose(offset.get()).lead)
  // Down a phone, names slide clear of the card in front.
  const clear = layout.overlap + LABEL_GAP
  const leadY = useTransform(offset, (d) => (layout.axis === "y" ? clamp(d, 0, 1) * clear : 0))
  const trailY = -clear
  const trail = useTransform(() => pose(offset.get()).trail)
  const scale = useTransform(() => pose(offset.get()).scale)
  // Only the face grows; the button under the pointer keeps its size, so the
  // hover area never changes under the cursor. It grows rather than moving
  // forward in z, which would carry it through the cards stacked over it.
  const liftScale = useTransform(lift, (v) => 1 + v * 0.04)
  const opacity = useTransform(() => pose(offset.get()).opacity * presence.get() * Math.min(1, dealt.get() * 1.5))
  const shade = useTransform(() => pose(offset.get()).shade * (1 - lift.get()))

  return (
    <m.button ref={cardRef} type="button" data-card={index} tabIndex={tabIndex}
      aria-hidden={faded || undefined} aria-label={`${vibe.name}, ${vibe.count} playable tracks`} aria-current={front || undefined}
      className={cn("group absolute rounded-[1.4rem] outline-none will-change-transform", chosen ? "cursor-default" : !faded && "pointer-events-auto")}
      style={{
        left: `${centre.x * 100}%`, top: `${centre.y * 100}%`, width: cardW, height: cardH, marginLeft: -cardW / 2, marginTop: -cardH / 2,
        x, y, z, scale, opacity,
      }}
      onPointerEnter={(event) => { if (event.pointerType === "mouse") onHover(true) }}
      onPointerLeave={() => { pointerRef.current = null; onHover(false) }}
      onPointerMove={(event) => {
        if (!glow) return
        const element = event.currentTarget
        pointerRef.current = { x: event.nativeEvent.offsetX / element.offsetWidth, y: event.nativeEvent.offsetY / element.offsetHeight }
      }}
      // Pointer clicks are read by the hand, so a drag never counts as one; this answers Enter and Space.
      onClick={(event) => { if (event.detail === 0) onActivate() }}>
      <m.span aria-hidden="true" style={{ scale: liftScale }}
        className={cn(CARD, "pointer-events-none absolute inset-0 block will-change-transform group-focus-visible:ring-[3px] group-focus-visible:ring-white/70")}>
      <LedMatrix look={look} cols={18} energy={front || hot || chosen ? 1 : 0.3} pointer={pointerRef} still={still}
        className="absolute inset-0 size-full" />
      <span aria-hidden="true" className="pointer-events-none absolute inset-0 bg-[linear-gradient(160deg,rgb(255_255_255/0.1),transparent_35%)]" />
      <m.span aria-hidden="true" className="pointer-events-none absolute inset-0 bg-black" style={{ opacity: shade }} />
      <m.span className="pointer-events-none absolute inset-x-0 top-0" style={{ opacity: lead, y: leadY }}>
        <CardLabel vibe={vibe} large={false} reach={layout.axis === "y" ? clear : 0} className={cn("bg-linear-to-b", chosen && "opacity-0")} />
      </m.span>
      {layout.axis === "y" ? (
        <m.span className="pointer-events-none absolute inset-x-0 bottom-0" style={{ opacity: trail, y: trailY }}>
          <CardLabel vibe={vibe} large={false} reach={clear} className="bg-linear-to-t" edge="bottom" />
        </m.span>
      ) : (
        <m.span className="pointer-events-none absolute inset-x-0 top-0" style={{ opacity: trail }}>
          <CardLabel vibe={vibe} large={false} className="items-end bg-linear-to-b text-right" />
        </m.span>
      )}
      </m.span>
    </m.button>
  )
}

/** Shade past the label's outer edge, so a label slid inward keeps its darkest tone right to the card's edge. */
function CardLabel({ vibe, large, edge = "top", reach = 0, className }: { vibe: Vibe; large: boolean; edge?: "top" | "bottom"; reach?: number; className?: string }) {
  return (
    <span aria-hidden="true" className={cn(
      "relative flex flex-col items-start from-black/75 via-black/40 to-transparent text-left transition-opacity duration-300",
      large ? "px-5" : "px-3.5",
      edge === "top" ? (large ? "pt-4 pb-10" : "pt-3 pb-8") : (large ? "pt-10 pb-4" : "pt-8 pb-3"),
      className,
    )}>
      {reach > 0 && <span className={cn("absolute inset-x-0 bg-black/75", edge === "top" ? "bottom-full" : "top-full")} style={{ height: reach }} />}
      <span className={cn("font-heading leading-tight whitespace-nowrap text-white", large ? "text-2xl" : "text-lg")}>{vibe.name}</span>
      <span className="text-xs text-white/65 tabular-nums">{vibe.count} playable</span>
    </span>
  )
}

/** Room between a phone card's name and the edge of the card in front of it. */
const LABEL_GAP = 8

const CARD = "overflow-hidden rounded-[1.4rem] shadow-[0_24px_60px_-20px_rgb(0_0_0/0.7)] ring-1 ring-white/12 outline-none"

// ── Details ─────────────────────────────────────────────────────────────────

interface VibeDetailsProps {
  vibe: Vibe | null
  open: boolean
  wide: boolean
  still: boolean
  slot: ReactNode
  onBack: () => void
  timing: VibeTiming
  blocked: string | null
  busy: boolean
  onPick: (vibe: Vibe) => void
}

const START: Record<VibeTiming, (name: string) => string> = {
  now: (name) => `Start ${name}`,
  "after-track": (name) => `Play ${name} after this track`,
  "when-clear": (name) => `Play ${name} when the queue clears`,
}

/** A chosen vibe: what it would play, and starting it. */
function VibeDetails({ vibe, open, wide, still, slot, onBack, timing, blocked, busy, onPick }: VibeDetailsProps) {
  if (!vibe) return null
  return (
    <div inert={!open} className={cn(
      "absolute inset-0 z-50 flex items-center justify-center overflow-y-auto px-6 pt-20 pb-8",
      wide ? "flex-row gap-14" : "flex-col gap-5",
      !open && "pointer-events-none",
    )}>
      {slot}
      <m.div
        key={vibe.name}
        className="w-full max-w-sm"
        initial={still ? false : { opacity: 0, x: wide ? 24 : 0, y: wide ? 0 : 16 }}
        animate={open ? { opacity: 1, x: 0, y: 0 } : { opacity: 0, x: 0, y: 0 }}
        transition={still ? { duration: 0 } : { ...SPRING, delay: open ? 0.14 : 0 }}
      >
        <Button variant="ghost" size="sm" className="-ml-3 text-muted-foreground" onClick={onBack}>
          <ArrowLeftIcon data-icon="inline-start" aria-hidden="true" />All vibes
        </Button>
        <h2 className="mt-3 font-heading text-4xl leading-none">{vibe.name}</h2>
        <p className="mt-2 text-sm text-muted-foreground tabular-nums">{vibe.count} playable tracks</p>
        <ul className="mt-6 grid gap-3">
          {vibe.examples.map((track) => (
            <li key={`${track.artist}-${track.title}`} className="min-w-0">
              <p className="truncate text-sm">{track.title}</p>
              <p className="truncate text-xs text-muted-foreground">{track.artist}</p>
            </li>
          ))}
        </ul>
        <div className="mt-8 grid gap-2">
          <Button size="xl" autoFocus disabled={busy || Boolean(blocked)} onClick={() => onPick(vibe)}>
            <PlayIcon weight="fill" data-icon="inline-start" aria-hidden="true" />{START[timing](vibe.name)}
          </Button>
          {blocked && <p className="text-sm text-muted-foreground">{blocked}</p>}
        </div>
      </m.div>
    </div>
  )
}
