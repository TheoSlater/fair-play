/** Title, artist, album and where the track comes from. */
import { AnimatePresence, m, useIsPresent } from "motion/react"
import { useLayoutEffect, useRef, useState, type ReactNode, type Ref } from "react"
import { ServiceIcon } from "@/components/brand/service-icon"
import { ExplicitMark } from "@/components/ui/explicit-mark"
import { CopyableText, OpenableText } from "./CopyableText"
import { titleLength } from "@/lib/format"
import { MUSIC_APPS, musicLink, type LinkKind } from "@/lib/music-links"
import type { StageModel } from "@/lib/stage"
import { useSettings } from "@/providers/settings"

/**
 * Click to open in your music app (or to copy, without one), but only for a
 * real track, not for "Tuning in" or "Nothing on the speakers".
 */
function Copyable({ stage, label, text }: { stage: StageModel; label: LinkKind; text: string }) {
  const app = useSettings().settings.musicApp
  if (!stage.source) return <>{text}</>
  const href = musicLink(app, label, stage)
  if (href) return <OpenableText text={text} label={label} href={href} app={MUSIC_APPS.find((a) => a.value === app)?.label ?? ""} />
  return <CopyableText text={text} label={label} />
}

/** An empty row keeps its height, so nothing below it moves between states. */
const hold = (text: string) => text || "\u00a0"

/** When the title wraps to more or fewer lines, the rows under it glide to their new place. */
export const GLIDE = { layout: "position", transition: { layout: { type: "spring", duration: 0.45, bounce: 0 } } } as const

/**
 * `action` sits at the end of the source row (the like heart). Every row is
 * always rendered, so the player holds still whatever the state; only the
 * title's line count can move what follows, and that glides.
 */
export function NowPlaying({ stage, action, waitingForAudio = false }: { stage: StageModel; action?: ReactNode; waitingForAudio?: boolean }) {
  const titleRef = useRef<HTMLSpanElement>(null)
  const [clamped, setClamped] = useState(false)
  // Only a clamped title gets a tooltip; otherwise it would repeat what is visible.
  useLayoutEffect(() => {
    const head = titleRef.current
    if (!head) return
    const measure = () => setClamped(head.scrollHeight > head.clientHeight + 1)
    measure()
    if (typeof ResizeObserver === "undefined") return
    const observer = new ResizeObserver(measure)
    observer.observe(head)
    return () => observer.disconnect()
  }, [stage.title])

  return (
    <>
      <p role="status" className="now-state mb-3 text-sm font-medium text-muted-foreground">
        {!waitingForAudio && (stage.kind === "play" || stage.kind === "loading") && <span className="playing-wave" data-loading={stage.kind === "loading" || undefined} aria-hidden="true"><i /><i /><i /><i /></span>}
        {hold(waitingForAudio ? "" : stage.state)}
      </p>
      {/* A new title blurs in over the old one as it lifts away; both share one
          grid cell, so the heading is as tall as the taller while they cross. */}
      <h1
        id="track-title"
        data-length={titleLength(stage.title)}
        title={clamped ? stage.title : undefined}
        className="now-title relative grid max-w-[18ch] font-heading leading-[1.1] font-normal tracking-[-0.022em] text-foreground"
      >
        <AnimatePresence initial={false}>
          <TitleText key={stage.title} ref={titleRef}>
            <Copyable text={stage.title} label="title" stage={stage} />
            {stage.explicit && <ExplicitMark className="ml-[0.4em] -translate-y-[0.1em] text-lg sm:text-xl" />}
          </TitleText>
        </AnimatePresence>
      </h1>
      <m.p {...GLIDE} className="now-artist now-compact-gap mt-4 text-xl text-foreground/90 sm:text-2xl">
        {stage.artist ? <Copyable text={stage.artist} label="artist" stage={stage} /> : hold("")}
      </m.p>
      <m.p {...GLIDE} className="now-album mt-1 text-base text-muted-foreground">
        {stage.album ? <Copyable text={stage.album} label="album" stage={stage} /> : hold("")}
      </m.p>
      <m.div {...GLIDE} className="now-compact-gap mt-6 flex items-end gap-x-6" data-empty={!stage.source || undefined}>
        {stage.source ? (<>
          <dl className="flex flex-1 flex-wrap gap-x-10 gap-y-2 text-sm">
            <div>
              <dt className="text-muted-foreground">Source</dt>
              <dd className="mt-0.5 flex items-center gap-1.5 text-foreground"><ServiceIcon service={stage.service} />{stage.source}</dd>
            </div>
            {stage.requester && (
              <div>
                <dt className="text-muted-foreground">Requested by</dt>
                <dd className="mt-0.5 text-foreground">{stage.requester}</dd>
              </div>
            )}
            {stage.vibe && (
              <div>
                <dt className="text-muted-foreground">Vibe</dt>
                <dd className="mt-0.5 text-foreground">{stage.vibe}</dd>
              </div>
            )}
          </dl>
        </>) : (
          <dl aria-hidden="true" className="invisible text-sm"><dt>{hold("")}</dt><dd className="mt-0.5 flex items-center gap-1.5">{hold("")}</dd></dl>
        )}
        {/* The heart's slot is kept even when there is nothing to like. */}
        <div className="like-slot shrink-0">{action}</div>
      </m.div>
    </>
  )
}

/**
 * One title. A leaving title steps out of the flow the moment it starts to
 * fade, so the heading takes the new title's height at once and the rows
 * below glide with it instead of snapping when the fade ends.
 */
function TitleText({ ref, children }: { ref: Ref<HTMLSpanElement>; children: ReactNode }) {
  const present = useIsPresent()
  return (
    <m.span ref={ref} className={present ? "now-title-text [grid-area:1/1]" : "now-title-text absolute inset-x-0 top-0"}
      initial={{ opacity: 0, y: "0.25em", filter: "blur(6px)" }}
      animate={{ opacity: 1, y: 0, filter: "blur(0px)" }}
      exit={{ opacity: 0, y: "-0.2em", filter: "blur(6px)" }}
      transition={{ type: "spring", duration: 0.5, bounce: 0 }}>
      {children}
    </m.span>
  )
}
