/**
 * The empty queue's dot-matrix display: a breathing line with a blip passing
 * through, which rises into a waveform while `eager` (the Find a track button
 * is hovered or focused). Dots fade toward the edges, so it has no border.
 * Drawn in the room's primary colour; reduced motion draws one still frame.
 */
import { cn } from "cn"
import { useEffect, useRef } from "react"

export function IdleMatrix({ eager = false, cols: COLS = 22, rows: ROWS = 11, className }: {
  eager?: boolean
  cols?: number
  rows?: number
  className?: string
}) {
  const canvas = useRef<HTMLCanvasElement>(null)
  const want = useRef(0)
  useEffect(() => { want.current = eager ? 1 : 0 }, [eager])

  useEffect(() => {
    const node = canvas.current
    const ctx = node?.getContext("2d")
    if (!node || !ctx) return
    const still = window.matchMedia("(prefers-reduced-motion: reduce)").matches
      || document.documentElement.dataset.motion === "reduce"
    let raf = 0
    let level = 0
    let size = { cell: 0, rad: 0, ox: 0, oy: 0 }
    let ink = ""
    let inked = 0
    const measure = () => {
      const dpr = window.devicePixelRatio || 1
      node.width = Math.round(node.clientWidth * dpr)
      node.height = Math.round(node.clientHeight * dpr)
      const cell = node.width / (COLS + 2)
      size = { cell, rad: cell * 0.34, ox: cell * 1.5, oy: (node.height - cell * (ROWS - 1)) / 2 }
      ink = getComputedStyle(node).color
    }
    measure()
    const start = performance.now()
    const frame = (now: number) => {
      const t = (now - start) / 1000
      level += (want.current - level) * 0.08
      // The room's colour follows the artwork; pick it up as it changes.
      if (now - inked > 1000) { ink = getComputedStyle(node).color; inked = now }
      const { cell, rad, ox, oy } = size
      ctx.clearRect(0, 0, node.width, node.height)
      const blip = ((t % 4.2) / 2.6) * (COLS + 6) - 3
      for (let c = 0; c < COLS; c++) {
        const breathe = 0.6 + 0.4 * Math.sin(t * 1.4 - c * 0.45)
        const pulse = Math.exp(-((c - blip) ** 2) / 1.6) * 4
        const music = level * (2.5 + 2.5 * Math.abs(Math.sin(t * 6 + c * 1.7) * Math.cos(t * 2.3 + c * 0.6))) * (1 - Math.abs(c - COLS / 2) / COLS)
        const height = 1 + breathe + pulse + music
        for (let r = 0; r < ROWS; r++) {
          const fromMid = Math.abs(r - (ROWS - 1) / 2) * 2
          const ex = (c - (COLS - 1) / 2) / ((COLS - 1) / 2)
          const ey = (r - (ROWS - 1) / 2) / ((ROWS - 1) / 2)
          const edge = Math.max(0, 1 - Math.hypot(ex, ey * 0.8)) ** 0.8
          const lit = fromMid < height - 1 ? 1 : fromMid < height ? 0.4 : 0.07
          ctx.globalAlpha = (0.08 + 0.92 * edge) * lit
          ctx.fillStyle = ink
          ctx.shadowColor = ink
          ctx.shadowBlur = lit === 1 ? rad * 2.5 : 0
          ctx.beginPath()
          ctx.arc(ox + c * cell, oy + r * cell, rad, 0, Math.PI * 2)
          ctx.fill()
        }
      }
      if (!still && !document.hidden) raf = requestAnimationFrame(frame)
    }
    const resume = () => { cancelAnimationFrame(raf); raf = requestAnimationFrame(frame) }
    const resize = new ResizeObserver(() => { measure(); if (still) resume() })
    resize.observe(node)
    document.addEventListener("visibilitychange", resume)
    raf = requestAnimationFrame(frame)
    return () => {
      cancelAnimationFrame(raf)
      resize.disconnect()
      document.removeEventListener("visibilitychange", resume)
    }
  }, [COLS, ROWS])

  return <canvas ref={canvas} aria-hidden="true" className={cn("text-primary", className)} />
}
