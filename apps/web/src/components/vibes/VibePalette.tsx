import { useMotionValueEvent, type MotionValue } from "motion/react"
import { useLayoutEffect, useRef, type RefObject } from "react"
import { paintRoom } from "@/lib/theme/apply"
import type { Theme } from "@/lib/theme/generate"
import { vibeBlendAt } from "./theme"

export function VibePalette({ progress, themes, title, close }: {
  progress: MotionValue<number>
  themes: Theme[]
  title: RefObject<HTMLHeadingElement | null>
  close: RefObject<SVGSVGElement | null>
}) {
  const room = useRef<HTMLDivElement>(null)
  const painted = useRef<Array<Theme | undefined>>([])

  function blend(position: number) {
    const layers = room.current?.children
    if (!layers) return
    const { from, to, fraction, lowerSlot } = vibeBlendAt(position, themes.length)
    // Alternate the slots at each boundary so the visible texture stays in
    // place. Only repaint the layer that is entering the blend.
    const indices = lowerSlot ? [to, from] : [from, to]
    for (const [slot, index] of indices.entries()) {
      const layer = layers[slot] as HTMLDivElement
      const theme = themes[index]
      if (painted.current[slot] !== theme) {
        paintRoom(layer, theme.room)
        painted.current[slot] = theme
      }
      const lower = slot === lowerSlot
      layer.style.zIndex = lower ? "0" : "1"
      layer.style.opacity = lower ? "1" : String(fraction)
    }

    const a = themes[from].tokens.primary
    const b = themes[to].tokens.primary
    const accent = `color-mix(in oklab, ${a}, ${b} ${fraction * 100}%)`
    title.current?.style.setProperty("color", accent)
    close.current?.style.setProperty("color", accent)
  }

  useMotionValueEvent(progress, "change", blend)
  // Apply the current position before the picker is painted, including when
  // the catalogue first arrives or the layout changes.
  useLayoutEffect(() => {
    blend(progress.get())
    const heading = title.current
    const closeIcon = close.current
    return () => {
      heading?.style.removeProperty("color")
      closeIcon?.style.removeProperty("color")
    }
  })

  return (
    <div ref={room} aria-hidden="true" className="vibe-palette pointer-events-none absolute inset-0 opacity-65">
      {[0, 1].map((slot) => (
        <div key={slot} className="room-layer">
          <i /><i /><i /><i />
        </div>
      ))}
    </div>
  )
}
