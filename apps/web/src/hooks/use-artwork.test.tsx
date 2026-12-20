import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import * as extract from "@/lib/palette/extract"
import { themeController } from "@/lib/theme/controller"
import { applyTokens } from "@/lib/theme/apply"
import { REST_THEME, generateTheme } from "@/lib/theme/generate"
import { COVERS } from "@/test/covers"
import { useArtwork, type ImageLoader } from "./use-artwork"

/** An image loader whose loads the test resolves or rejects by hand, in any order. */
function controlledLoader() {
  const pending = new Map<string, { resolve: (img: HTMLImageElement) => void; reject: (e: Error) => void }>()
  const load: ImageLoader = (url) => new Promise((resolve, reject) => { pending.set(url, { resolve, reject }) })
  return {
    load,
    // act() with a promise flushes the load's .then before the test continues.
    finish: (url: string) => act(() => { pending.get(url)?.resolve(new Image()); return Promise.resolve() }),
    fail: (url: string) => act(() => { pending.get(url)?.reject(new Error("404")); return Promise.resolve() }),
  }
}

const start = (url: string | null): { url: string | null } => ({ url })

const warm = extract.paletteFromPixels(COVERS.warmOrange)
const blue = extract.paletteFromPixels(COVERS.coolBlue)

beforeEach(() => {
  themeController.reset()
  document.documentElement.removeAttribute("style")
  vi.spyOn(extract, "extractPalette").mockImplementation((_img, key) => (key?.includes("blue") ? blue : warm))
})
afterEach(() => vi.restoreAllMocks())

describe("useArtwork", () => {
  it("keeps the old cover up until the new one has loaded, then themes in the same step", async () => {
    const loader = controlledLoader()
    const { result, rerender } = renderHook(({ url }) => useArtwork(url, loader.load, 0), { initialProps: start("/art/warm") })
    expect(result.current.status).toBe("loading")
    await loader.finish("/art/warm")
    expect(result.current).toEqual({ shown: "/art/warm", status: "ready" })
    expect(themeController.theme.key).toBe("/art/warm")

    rerender({ url: "/art/blue" })
    expect(result.current).toEqual({ shown: "/art/warm", status: "loading" })
    expect(themeController.theme.key).toBe("/art/warm")
    await loader.finish("/art/blue")
    expect(result.current.shown).toBe("/art/blue")
    expect(themeController.theme.key).toBe("/art/blue")
  })

  it("never lets a slow earlier cover win a rapid change", async () => {
    const loader = controlledLoader()
    const { result, rerender } = renderHook(({ url }) => useArtwork(url, loader.load, 0), { initialProps: start("/art/one") })
    rerender({ url: "/art/two" })
    rerender({ url: "/art/blue" })
    await loader.finish("/art/blue")
    await loader.finish("/art/one") // arrives last, must be ignored
    await loader.fail("/art/two")
    expect(result.current.shown).toBe("/art/blue")
    expect(themeController.theme.key).toBe("/art/blue")
  })

  it("returns to the resting theme when the artwork fails or is missing", async () => {
    const loader = controlledLoader()
    const { result, rerender } = renderHook(({ url }) => useArtwork(url, loader.load, 0), { initialProps: start("/art/warm") })
    await loader.finish("/art/warm")
    rerender({ url: "/art/broken" })
    await loader.fail("/art/broken")
    expect(result.current).toEqual({ shown: null, status: "none" })
    expect(themeController.theme.key).toBe("rest")

    rerender({ url: "/art/warm" })
    await loader.finish("/art/warm")
    rerender({ url: null })
    await waitFor(() => expect(themeController.theme.key).toBe("rest"))
    expect(result.current.shown).toBeNull()
  })

  it("does nothing when a poll repeats the same artwork", async () => {
    const loader = controlledLoader()
    const spy = vi.fn(loader.load)
    const { rerender } = renderHook(({ url }) => useArtwork(url, spy, 0), { initialProps: start("/art/warm") })
    await loader.finish("/art/warm")
    rerender({ url: "/art/warm" })
    rerender({ url: "/art/warm" })
    expect(spy).toHaveBeenCalledTimes(1)
  })
})

describe("theme application", () => {
  it("writes every token once on the theme root and skips unchanged values", () => {
    if (!warm) throw new Error("no palette")
    const theme = generateTheme("warm", warm)
    const root = document.createElement("div")
    const setProperty = vi.spyOn(root.style, "setProperty")
    applyTokens(theme, root)
    expect(root.style.getPropertyValue("--primary")).toBe(theme.tokens.primary)
    expect(root.dataset.room).toBe("colour")
    const firstPass = setProperty.mock.calls.length
    applyTokens(theme, root)
    expect(setProperty.mock.calls.length).toBe(firstPass)
  })

  it("notifies the room once per distinct theme", () => {
    const listener = vi.fn()
    themeController.subscribe(listener)
    expect(listener).toHaveBeenCalledWith(REST_THEME) // painted immediately
    if (!warm) throw new Error("no palette")
    const theme = generateTheme("warm", warm)
    themeController.show(theme)
    themeController.show(theme)
    expect(listener).toHaveBeenCalledTimes(2)
  })
})

describe("skeleton timing", () => {
  it("keeps the previous cover for a fast load and shows the skeleton only for a slow one", async () => {
    vi.useFakeTimers()
    const loader = controlledLoader()
    const { result, rerender } = renderHook(({ url }) => useArtwork(url, loader.load, 120), { initialProps: start("/art/warm") })
    await loader.finish("/art/warm")
    rerender({ url: "/art/blue" })
    act(() => { vi.advanceTimersByTime(60) })
    expect(result.current).toEqual({ shown: "/art/warm", status: "ready" }) // fast: no skeleton yet
    act(() => { vi.advanceTimersByTime(100) })
    expect(result.current).toEqual({ shown: "/art/warm", status: "loading" }) // slow: skeleton, theme unchanged
    expect(themeController.theme.key).toBe("/art/warm")
    await loader.finish("/art/blue")
    expect(result.current).toEqual({ shown: "/art/blue", status: "ready" })
    vi.useRealTimers()
  })
})
