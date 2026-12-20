/**
 * The room behind everything: two stacked layers of colour pools. The theme
 * controller paints the hidden layer and flips which one is in front; CSS
 * crossfades opacity over the same duration as the token tween. Painting
 * happens on the elements directly, outside React rendering.
 */
import { useEffect, useRef } from "react"
import { paintRoom } from "@/lib/theme/apply"
import { themeController } from "@/lib/theme/controller"
import type { Theme } from "@/lib/theme/generate"

/** The crossfade's length in ms, as the theme root currently sets it. */
function crossfadeMs(): number {
  const value = getComputedStyle(document.documentElement).getPropertyValue("--theme-duration").trim()
  const ms = value.endsWith("ms") ? parseFloat(value) : parseFloat(value) * 1000
  return Number.isFinite(ms) ? ms : 0
}

export function AmbientBackground() {
  const layers = useRef<(HTMLDivElement | null)[]>([null, null])
  const front = useRef(0)
  const shownKey = useRef<string | null>(null)

  useEffect(() => {
    // The hidden layer is only repainted once it is fully hidden: a theme that
    // arrives mid-crossfade (a vibe swept past) waits for the fade to finish,
    // then the room goes straight to the latest one. Repainting a layer that is
    // still showing would snap its colours.
    let fadingUntil = 0
    let waiting: Theme | null = null
    let timer: ReturnType<typeof setTimeout> | undefined
    const show = (theme: Theme) => {
      if (theme.key === shownKey.current) return
      const first = shownKey.current === null
      shownKey.current = theme.key
      const next = first ? front.current : 1 - front.current
      const nextLayer = layers.current[next]
      const previous = layers.current[front.current]
      if (!nextLayer) return
      paintRoom(nextLayer, theme.room)
      nextLayer.toggleAttribute("data-front", true)
      if (!first && previous) previous.toggleAttribute("data-front", false)
      front.current = next
      fadingUntil = first ? 0 : performance.now() + crossfadeMs()
    }
    const flush = () => {
      timer = undefined
      const theme = waiting
      waiting = null
      if (theme) show(theme)
    }
    const unsubscribe = themeController.subscribe((theme) => {
      const wait = fadingUntil - performance.now()
      if (wait <= 0 && !timer) return show(theme)
      waiting = theme
      timer ??= setTimeout(flush, Math.max(0, wait))
    })
    return () => {
      unsubscribe()
      clearTimeout(timer)
    }
  }, [])

  return (
    <div className="room" aria-hidden="true">
      {[0, 1].map((i) => (
        <div key={i} ref={(el) => { layers.current[i] = el }} className="room-layer">
          <i />
          <i />
          <i />
          <i />
        </div>
      ))}
      <div className="room-grain" />
    </div>
  )
}
