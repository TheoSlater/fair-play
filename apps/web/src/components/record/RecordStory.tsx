/**
 * Track Record as a story: one card at a time over the blurred app, moving
 * on by itself. Tap the right of a card for the next, the left for the last;
 * press and hold to pause; arrow keys and space do the same. On wide screens
 * the chapters sit beside the card for jumping around.
 */
import { Dialog as DialogPrimitive } from "@base-ui/react/dialog"
import { PauseIcon, PlayIcon, XIcon } from "@phosphor-icons/react"
import { cn } from "cn"
import { AnimatePresence, m, useReducedMotion } from "motion/react"
import { useCallback, useEffect, useMemo, useRef, useState, type PointerEvent, type ReactNode } from "react"
import { panelBackdrop } from "@/components/shell/PanelDialog"
import { Button } from "@/components/ui/button"
import { Dialog, DialogPortal } from "@/components/ui/dialog"
import { DotText } from "@/components/stats/dots"
import { PALETTES } from "@/components/vibes/led"
import { useLatched } from "@/hooks/use-latched"
import { useRecord } from "@/hooks/use-record"
import type { RecordDeck } from "@/lib/api/types"
import { CARD_NAMES, CHAPTER_NAMES, knownKind, renderCard } from "./cards"
import { rangeTitle } from "./copy"
import { Body, Card, Title } from "./parts"

/** Seconds each card stays up. */
const SECONDS = 8
/** A press longer than this pauses instead of moving on. */
const HOLD_MS = 220

export interface RecordRange {
  from: string
  to: string
}

export function RecordStory({ range, onClose }: { range: RecordRange | null; onClose: () => void }) {
  // Keep the last range through the closing fade.
  const shown = useLatched(range)
  const record = useRecord(shown)
  const title = shown ? `Track Record, ${rangeTitle(shown.from, shown.to)}` : "Track Record"
  return (
    <Dialog open={!!range} onOpenChange={(open) => { if (!open) onClose() }}>
      <DialogPortal>
        {/* Opened from Settings, so nested: Base UI drops nested backdrops unless forced. */}
        <DialogPrimitive.Backdrop forceRender className={cn(panelBackdrop, "bg-black/60")} />
        <DialogPrimitive.Popup
          className="dark fixed inset-0 z-50 flex items-center justify-center text-white outline-none transition-opacity duration-300 ease-out data-ending-style:opacity-0 data-starting-style:opacity-0 motion-reduce:transition-none">
          <DialogPrimitive.Title className="sr-only">{title}</DialogPrimitive.Title>
          <DialogPrimitive.Close render={<Button variant="glass" size="icon-lg" className="absolute top-[max(1rem,env(safe-area-inset-top))] right-4 z-30 sm:right-6" />}>
            <XIcon aria-hidden="true" />
            <span className="sr-only">Close</span>
          </DialogPrimitive.Close>
          {record.data ? (
            <Player key={`${record.data.from}-${record.data.to}`} deck={record.data} />
          ) : (
            <Frame>
              <Card palette={PALETTES.chalk}>
                {record.isError ? (
                  <div className="my-auto">
                    <Title>Couldn’t tell this story</Title>
                    <Body>{record.error instanceof Error ? record.error.message : "Try again in a moment."}</Body>
                    <Button variant="glass" size="lg" className="mt-6" onClick={() => void record.refetch()}>Try again</Button>
                  </div>
                ) : (
                  <div role="status" className="my-auto">
                    <DotText text="..." ink={PALETTES.chalk.ink} dim={PALETTES.chalk.dim} />
                    <span className="sr-only">Loading the story</span>
                  </div>
                )}
              </Card>
            </Frame>
          )}
        </DialogPrimitive.Popup>
      </DialogPortal>
    </Dialog>
  )
}

/** The card's box: a tall card centred on wide screens, the whole screen on a phone. */
function Frame({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <div className={cn("relative h-dvh w-full sm:aspect-[9/16] sm:h-[min(48rem,calc(100dvh-5rem))] sm:w-auto", className)}>
      {children}
    </div>
  )
}

function Player({ deck }: { deck: RecordDeck }) {
  const still = !!useReducedMotion()
  const cards = useMemo(() => deck.cards.filter((card) => knownKind(card.kind)), [deck])
  const [at, setAt] = useState({ index: 0, dir: 1 })
  // Reduced motion starts paused: nothing moves on until asked.
  const [paused, setPaused] = useState(still)
  const [held, setHeld] = useState(false)
  const press = useRef<{ at: number; x: number } | null>(null)
  const holdTimer = useRef<number | undefined>(undefined)

  const go = useCallback((step: number) => {
    setAt(({ index }) => ({ index: Math.max(0, Math.min(cards.length - 1, index + step)), dir: step }))
  }, [cards.length])
  const jump = (index: number) => setAt((current) => ({ index, dir: index >= current.index ? 1 : -1 }))

  useEffect(() => {
    const key = (event: KeyboardEvent) => {
      if (event.target instanceof HTMLElement && event.target.closest("input, textarea, select")) return
      if (event.key === "ArrowRight") go(1)
      else if (event.key === "ArrowLeft") go(-1)
      else if (event.key === " " && !(event.target instanceof HTMLElement && event.target.closest("button, a"))) {
        event.preventDefault()
        setPaused((p) => !p)
      }
    }
    // Capture: the dialog's focus handling stops keys bubbling to the window.
    window.addEventListener("keydown", key, true)
    return () => window.removeEventListener("keydown", key, true)
  }, [go])
  useEffect(() => () => window.clearTimeout(holdTimer.current), [])

  const card = cards[at.index]
  const last = at.index === cards.length - 1
  const running = !paused && !held
  const slide = still ? 0 : 60

  // Press and hold pauses; a quick tap on either side moves.
  const down = (event: PointerEvent<HTMLDivElement>) => {
    if (event.button !== 0 || (event.target instanceof HTMLElement && event.target.closest("button, a"))) return
    press.current = { at: performance.now(), x: event.clientX }
    holdTimer.current = window.setTimeout(() => setHeld(true), HOLD_MS)
  }
  const up = (event: PointerEvent<HTMLDivElement>) => {
    window.clearTimeout(holdTimer.current)
    const start = press.current
    press.current = null
    if (held) {
      setHeld(false)
      return
    }
    if (!start || performance.now() - start.at > HOLD_MS) return
    const box = event.currentTarget.getBoundingClientRect()
    go(start.x - box.left < box.width * 0.3 ? -1 : 1)
  }
  const cancel = () => {
    window.clearTimeout(holdTimer.current)
    press.current = null
    setHeld(false)
  }

  return (
    <div className="flex size-full items-center justify-center gap-10 sm:size-auto">
      <Frame>
        {/* Progress: one segment per card, the current one filling. */}
        <div className="absolute inset-x-4 top-[max(1rem,env(safe-area-inset-top))] z-20 flex gap-1 max-sm:right-20" aria-hidden="true">
          {cards.map((c, i) => (
            <span key={c.id} className="h-[3px] flex-1 overflow-hidden rounded-full bg-white/25">
              {i < at.index && <span className="block size-full bg-white" />}
              {i === at.index && (
                <span key={`${c.id}-${at.index}`} className="block size-full origin-left bg-white"
                  onAnimationEnd={() => { if (!last) go(1) }}
                  style={still ? { transform: "scaleX(1)" } : { animation: `record-fill ${SECONDS}s linear forwards`, animationPlayState: running ? "running" : "paused" }} />
              )}
            </span>
          ))}
        </div>

        <div className="absolute inset-0 touch-pan-y select-none" onPointerDown={down} onPointerUp={up} onPointerCancel={cancel} onPointerLeave={cancel}
          onContextMenu={(event) => event.preventDefault()}>
          <AnimatePresence initial={false} custom={at.dir}>
            <m.div key={card.id} custom={at.dir} className="absolute inset-0"
              aria-roledescription="slide" aria-label={`${at.index + 1} of ${cards.length}: ${CARD_NAMES[card.kind] ?? card.kind}`}
              variants={{
                enter: (dir: number) => ({ opacity: 0, x: dir * slide, scale: still ? 1 : 0.97 }),
                center: { opacity: 1, x: 0, scale: 1 },
                exit: (dir: number) => ({ opacity: 0, x: -dir * slide, scale: still ? 1 : 0.97 }),
              }}
              initial="enter" animate="center" exit="exit" transition={{ type: "spring", duration: 0.55, bounce: 0 }}>
              {renderCard(card, deck)}
            </m.div>
          </AnimatePresence>
        </div>

        {/* Keyboard and screen reader controls; touch uses the card itself. */}
        <div className="sr-only focus-within:not-sr-only focus-within:absolute focus-within:inset-x-4 focus-within:bottom-4 focus-within:z-20 focus-within:flex focus-within:gap-2">
          <Button variant="glass" size="sm" onClick={() => go(-1)} disabled={at.index === 0}>Previous</Button>
          <Button variant="glass" size="sm" onClick={() => setPaused((p) => !p)}>{paused ? "Play" : "Pause"}</Button>
          <Button variant="glass" size="sm" onClick={() => go(1)} disabled={last}>Next</Button>
        </div>
      </Frame>

      <nav aria-label="Chapters" className="hidden max-h-[min(48rem,calc(100dvh-5rem))] w-56 content-start gap-5 overflow-y-auto pt-1 pr-2 [scrollbar-width:none] lg:grid">
        <div className="flex items-center gap-3">
          <Button variant="glass" size="icon" aria-label={paused ? "Play" : "Pause"} onClick={() => setPaused((p) => !p)}>
            {paused ? <PlayIcon weight="fill" aria-hidden="true" /> : <PauseIcon weight="fill" aria-hidden="true" />}
          </Button>
          <span className="text-sm text-white/55 tabular-nums">{at.index + 1} of {cards.length}</span>
        </div>
        {deck.chapters.map((chapter) => {
          const inChapter = cards.map((c, i) => [c, i] as const).filter(([c]) => c.chapter === chapter)
          if (!inChapter.length) return null
          return (
            <div key={chapter} className="grid gap-0.5">
              <p className="px-2 pb-1 text-[0.8125rem] text-white/45">{CHAPTER_NAMES[chapter] ?? chapter}</p>
              {inChapter.map(([c, i]) => (
                <button key={c.id} type="button" aria-current={i === at.index || undefined} onClick={() => jump(i)}
                  className="rounded-lg px-2 py-1 text-left text-sm text-white/65 outline-none transition-colors duration-150 hover:bg-white/8 hover:text-white focus-visible:ring-[3px] focus-visible:ring-ring/50 aria-[current]:bg-white/12 aria-[current]:text-white">
                  {CARD_NAMES[c.kind] ?? c.kind}
                </button>
              ))}
            </div>
          )
        })}
      </nav>
    </div>
  )
}
