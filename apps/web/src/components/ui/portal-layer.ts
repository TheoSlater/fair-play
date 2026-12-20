/**
 * The open sheet that dialogs should portal into.
 *
 * Vaul (our Sheet) is built on Radix Dialog and always traps focus inside its
 * content, whatever its `modal` prop says. A Base UI dialog opened on top of
 * an open sheet (the name prompt, the long-recording confirmation) would
 * render outside that trap and lose focus to it. So an open SheetContent
 * registers its element here, and DialogPortal renders into it: the dialog is
 * then inside the trap, and its own focus handling works as normal.
 */
import { useSyncExternalStore } from "react"

const layers: HTMLElement[] = []
const listeners = new Set<() => void>()
const notify = () => listeners.forEach((listener) => listener())

export function pushPortalLayer(element: HTMLElement): () => void {
  layers.push(element)
  notify()
  return () => {
    const index = layers.lastIndexOf(element)
    if (index >= 0) layers.splice(index, 1)
    notify()
  }
}

const top = (): HTMLElement | null => layers.at(-1) ?? null

export function usePortalLayer(): HTMLElement | null {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener)
      return () => { listeners.delete(listener) }
    },
    top,
    () => null,
  )
}
