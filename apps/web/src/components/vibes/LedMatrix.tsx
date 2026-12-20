/** A canvas LED panel that fills its parent. */
import { useEffect, useRef, type RefObject } from "react"
import { drawLed, onFrame, type Look } from "./led"

interface LedMatrixProps {
  look: Look
  /** Dots across. */
  cols?: number
  /** 0..1, eased toward on each frame. */
  energy: number
  /** Pointer over the panel in 0..1, or null; read every frame. */
  pointer?: RefObject<{ x: number; y: number } | null>
  /** Draw one frame and stop (reduced motion). */
  still?: boolean
  className?: string
}

export function LedMatrix({ look, cols = 22, energy, pointer, still, className }: LedMatrixProps) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const target = useRef(energy)
  useEffect(() => {
    target.current = energy
  }, [energy])

  useEffect(() => {
    const element = canvas.current
    const ctx = element?.getContext("2d")
    if (!element || !ctx) return
    let width = 0
    let height = 0
    let level = target.current
    let clock = look.seed % 1000
    let last = 0
    let visible = !("IntersectionObserver" in window)
    let stopFrame: (() => void) | undefined
    const paint = () => drawLed(ctx, width, height, look, clock, { cols, energy: level, pointer: pointer?.current ?? null })
    const startFrames = () => {
      if (still || !visible || stopFrame) return
      stopFrame = onFrame((now) => {
        const dt = last ? Math.min((now - last) / 1000, 0.1) : 0
        last = now
        level += (target.current - level) * Math.min(1, dt * 6)
        // The clock counts beats: an awake card runs in time, idle ones at half pace or so.
        clock += (dt * (look.bpm / 60) * (0.4 + level * 0.6)) / (look.stretch ?? 1)
        if (width && height) paint()
      })
    }
    const resize = new ResizeObserver(([entry]) => {
      const ratio = Math.min(window.devicePixelRatio || 1, 2)
      width = Math.round(entry.contentRect.width * ratio)
      height = Math.round(entry.contentRect.height * ratio)
      element.width = width
      element.height = height
      if (visible && width && height) paint()
    })
    resize.observe(element)
    const intersection = "IntersectionObserver" in window
      ? new IntersectionObserver(([entry]) => {
          visible = entry.isIntersecting
          if (visible) {
            last = 0
            if (width && height) paint()
            startFrames()
          } else {
            stopFrame?.()
            stopFrame = undefined
            last = 0
          }
        })
      : null
    intersection?.observe(element)
    if (visible) {
      if (width && height) paint()
      startFrames()
    }
    return () => {
      stopFrame?.()
      intersection?.disconnect()
      resize.disconnect()
    }
  }, [look, cols, pointer, still])

  return <canvas ref={canvas} aria-hidden="true" className={className} />
}
