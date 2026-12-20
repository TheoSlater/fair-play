/** The studio's LED panel: the vibe being built, playing in time. Fills its parent. */
import { useEffect, useRef, type RefObject } from "react"
import { onFrame } from "./led"
import { drawStudio, easeParams, mixPalette, type StudioArt } from "./studio-art"

interface StudioMatrixProps {
  art: StudioArt
  /** Pointer over the panel in 0..1, or null; read every frame. */
  pointer?: RefObject<{ x: number; y: number } | null>
  /** Draw changes as still frames (reduced motion). */
  still?: boolean
  /** Dots on whatever is behind rather than on the palette's ground. */
  clear?: boolean
  className?: string
}

/** Dots are about this many CSS pixels apart, like the vibe cards. */
const PITCH = 15

export function StudioMatrix({ art, pointer, still, clear, className }: StudioMatrixProps) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const target = useRef(art)
  const repaint = useRef<(() => void) | null>(null)

  useEffect(() => {
    target.current = art
    repaint.current?.()
  }, [art])

  useEffect(() => {
    const element = canvas.current
    const ctx = element?.getContext("2d")
    if (!element || !ctx) return
    let shown = { ...target.current }
    let from = shown.palette
    let fade = 1
    let beat = 0
    let last = 0
    let cols = 0
    let width = 0
    let height = 0
    let stop: (() => void) | undefined
    const paint = () => { if (cols && width && height) drawStudio(ctx, width, height, shown, { cols, beat, pointer: pointer?.current ?? null, clear }) }

    repaint.current = still ? () => { shown = { ...target.current }; paint() } : null
    const resize = new ResizeObserver(([entry]) => {
      const ratio = Math.min(window.devicePixelRatio || 1, 2)
      cols = Math.max(16, Math.round(entry.contentRect.width / PITCH))
      width = Math.round(entry.contentRect.width * ratio)
      height = Math.round(entry.contentRect.height * ratio)
      element.width = width
      element.height = height
      paint()
    })
    resize.observe(element)
    if (still) return () => { repaint.current = null; resize.disconnect() }

    // Only run while on screen: the panel scrolls away on phones.
    const visible = new IntersectionObserver(([entry]) => {
      stop?.()
      stop = undefined
      last = 0
      if (!entry.isIntersecting) return
      stop = onFrame((now) => {
        const dt = last ? Math.min((now - last) / 1000, 0.1) : 0
        last = now
        const goal = target.current
        if (goal.palette !== shown.palette && fade >= 1) { from = shown.palette; fade = 0 }
        fade = Math.min(1, fade + dt * 2.5)
        const params = easeParams(shown.params, goal.params, 1 - Math.exp(-dt * 5))
        shown = { seed: goal.seed, params, palette: fade < 1 ? mixPalette(from, goal.palette, fade) : goal.palette }
        // Keep the target palette object once the fade ends, so a later change is seen.
        if (fade >= 1) shown.palette = goal.palette
        beat += (dt * params.bpm) / 60
        paint()
      })
    })
    visible.observe(element)
    return () => {
      repaint.current = null
      resize.disconnect()
      visible.disconnect()
      stop?.()
    }
  }, [still, pointer, clear])

  return <canvas ref={canvas} aria-hidden="true" className={className} />
}
