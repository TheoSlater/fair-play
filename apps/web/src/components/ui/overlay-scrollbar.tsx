/**
 * One shared scrollbar thumb drawn over whichever vertical scroller is in use.
 * Native scrollbars are hidden app-wide (index.css), so none of them reserve a
 * gutter; this thumb fades in while a scroller scrolls or is hovered, fades
 * out after a moment, and can be dragged. Opt a scroller out with
 * data-no-scrollbar.
 */
import { useEffect, useRef } from "react"

const HIDE_AFTER = 900
const MIN_THUMB = 32
const INSET = 3

function scrollerOf(start: EventTarget | null): HTMLElement | null {
  for (let node = start instanceof Element ? start : null; node; node = node.parentElement) {
    if (!(node instanceof HTMLElement) || node.scrollHeight <= node.clientHeight + 1) continue
    const overflow = getComputedStyle(node).overflowY
    if (overflow !== "auto" && overflow !== "scroll") continue
    return node.closest("[data-no-scrollbar]") === node ? null : node
  }
  return null
}

export function OverlayScrollbar() {
  const thumb = useRef<HTMLDivElement>(null)

  useEffect(() => {
    const el = thumb.current
    if (!el) return
    let target: HTMLElement | null = null
    let hovered = false
    let hideTimer = 0
    let drag: { startY: number; startTop: number } | null = null

    const place = () => {
      if (!target || !target.isConnected) return hide(true)
      const box = target.getBoundingClientRect()
      const range = target.scrollHeight - target.clientHeight
      if (range <= 0) return hide(true)
      const track = box.height - INSET * 2
      const height = Math.max(MIN_THUMB, track * (target.clientHeight / target.scrollHeight))
      const y = box.top + INSET + (track - height) * (target.scrollTop / range)
      el.style.height = `${height}px`
      el.style.transform = `translate3d(${box.right - INSET - 6}px, ${y}px, 0)`
    }
    const show = () => {
      place()
      el.dataset.visible = ""
      window.clearTimeout(hideTimer)
      if (!hovered && !drag) hideTimer = window.setTimeout(() => hide(), HIDE_AFTER)
    }
    function hide(now = false) {
      if (drag) return
      window.clearTimeout(hideTimer)
      delete el?.dataset.visible
      if (now) target = null
    }

    const onScroll = (event: Event) => {
      const node = event.target
      if (!(node instanceof HTMLElement) || node.scrollHeight <= node.clientHeight + 1 || node.closest("[data-no-scrollbar]") === node) return
      target = node
      show()
    }
    const onOver = (event: PointerEvent) => {
      // A touch is not a hover: it never sends a matching leave, so the
      // thumb would stay up. Touch scrolling still shows it through onScroll.
      if (drag || event.target === el || event.pointerType === "touch") return
      const next = scrollerOf(event.target)
      if (next !== target) { hovered = false; if (!next) return hide() }
      target = next
      hovered = true
      show()
    }
    const onLeaveWindow = () => { hovered = false; hide() }

    const onDown = (event: PointerEvent) => {
      if (!target) return
      event.preventDefault()
      try { el.setPointerCapture(event.pointerId) } catch { /* a pointer that is already gone */ }
      drag = { startY: event.clientY, startTop: target.scrollTop }
      el.dataset.dragging = ""
    }
    const onMove = (event: PointerEvent) => {
      if (!drag || !target) return
      const box = target.getBoundingClientRect()
      const track = box.height - INSET * 2
      const height = el.getBoundingClientRect().height
      const range = target.scrollHeight - target.clientHeight
      target.scrollTop = drag.startTop + ((event.clientY - drag.startY) / Math.max(1, track - height)) * range
    }
    const onUp = () => {
      drag = null
      delete el.dataset.dragging
      show()
    }

    document.addEventListener("scroll", onScroll, { capture: true, passive: true })
    document.addEventListener("pointerover", onOver, { passive: true })
    document.documentElement.addEventListener("pointerleave", onLeaveWindow)
    window.addEventListener("resize", place)
    el.addEventListener("pointerdown", onDown)
    el.addEventListener("pointermove", onMove)
    el.addEventListener("pointerup", onUp)
    el.addEventListener("pointercancel", onUp)
    el.addEventListener("pointerenter", (event) => {
      if (event.pointerType === "touch") return
      hovered = true
      window.clearTimeout(hideTimer)
    })
    return () => {
      window.clearTimeout(hideTimer)
      document.removeEventListener("scroll", onScroll, { capture: true })
      document.removeEventListener("pointerover", onOver)
      document.documentElement.removeEventListener("pointerleave", onLeaveWindow)
      window.removeEventListener("resize", place)
    }
  }, [])

  return <div ref={thumb} aria-hidden="true" className="overlay-scrollbar" />
}
