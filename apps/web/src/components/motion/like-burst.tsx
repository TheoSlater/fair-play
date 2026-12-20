/**
 * A one-shot dot-matrix flourish around the heart: a ring of dots radiates
 * out and fades, leaving a few flickering dots that linger a moment longer. Drawn on a
 * canvas centred on its parent, in the room's primary colour. Mount it with a
 * new key to play it again; reduced motion skips it.
 */
import { useEffect, useRef } from "react"

const GRID = 21
const CELL = 6
const LENGTH = 1400
// The ring is out and gone by this share of the run; the flickers it leaves linger.
const RING_SHARE = 0.55

const ease = (t: number) => 1 - (1 - t) ** 3

export function LikeBurst() {
  const canvas = useRef<HTMLCanvasElement>(null)
  useEffect(() => {
    const node = canvas.current
    const ctx = node?.getContext("2d")
    if (!node || !ctx) return
    if (window.matchMedia("(prefers-reduced-motion: reduce)").matches || document.documentElement.dataset.motion === "reduce") return
    const dpr = window.devicePixelRatio || 1
    const size = GRID * CELL
    node.width = size * dpr
    node.height = size * dpr
    ctx.scale(dpr, dpr)
    const ink = getComputedStyle(node).color
    const twinkle = Array.from({ length: GRID * GRID }, () => Math.random())
    const start = performance.now()
    let frame = 0
    const draw = (now: number) => {
      const t = Math.min(1, (now - start) / LENGTH)
      ctx.clearRect(0, 0, size, size)
      ctx.fillStyle = ink
      ctx.shadowColor = ink
      // The ring stops short of the canvas and every dot fades toward the
      // edge, so the burst has no visible square around it.
      const ringT = Math.min(1, t / RING_SHARE)
      const ring = 3.5 + ease(ringT) * (GRID / 2 - 4.5)
      const fading = (1 - t) ** 0.8
      for (let col = 0; col < GRID; col++) {
        for (let row = 0; row < GRID; row++) {
          const dx = col - (GRID - 1) / 2
          const dy = row - (GRID - 1) / 2
          const distance = Math.hypot(dx, dy)
          const onRing = ringT < 0.1 ? 0 : Math.max(0, 1 - Math.abs(distance - ring) / 1.1) * (1 - ringT)
          const seed = twinkle[col * GRID + row]
          const flicker = 0.35 + 0.65 * Math.abs(Math.sin(now / 55 + seed * 40))
          const spark = distance > 3 && seed > 0.92 && distance < ring ? fading * flicker * 0.9 : 0
          const envelope = Math.max(0, 1 - distance / (GRID / 2 - 0.5)) ** 1.4
          const lit = Math.max(onRing * envelope * 0.6, spark * envelope * 0.6)
          if (lit < 0.03) continue
          ctx.globalAlpha = lit
          ctx.shadowBlur = lit > 0.5 ? 3 : 0
          ctx.beginPath()
          ctx.arc(col * CELL + CELL / 2, row * CELL + CELL / 2, CELL * 0.24, 0, Math.PI * 2)
          ctx.fill()
        }
      }
      if (t < 1) frame = requestAnimationFrame(draw)
      else ctx.clearRect(0, 0, size, size)
    }
    frame = requestAnimationFrame(draw)
    return () => cancelAnimationFrame(frame)
  }, [])
  return (
    <canvas ref={canvas} aria-hidden="true"
      className="pointer-events-none absolute top-1/2 left-1/2 size-[126px] -translate-x-1/2 -translate-y-1/2 text-primary" />
  )
}
