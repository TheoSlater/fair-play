/**
 * Artwork for the stage, and the theme that follows it.
 *
 * When the artwork URL changes (and only then), the cover is loaded and
 * decoded off-screen while the previous one stays up. Once ready, the cover
 * swaps and the theme moves to its palette in the same tick. Missing or
 * failed artwork returns the stage to the resting theme. A newer URL always
 * wins: a slow earlier load can never paint over it.
 */
import { useEffect, useRef, useState } from "react"
import { extractPalette } from "@/lib/palette/extract"
import { themeController } from "@/lib/theme/controller"
import { REST_THEME, generateTheme } from "@/lib/theme/generate"

export type ArtworkStatus = "none" | "loading" | "ready"

export interface ArtworkState {
  /** The cover currently on screen (the last one that loaded). */
  shown: string | null
  status: ArtworkStatus
}

export type ImageLoader = (url: string) => Promise<HTMLImageElement>

const imageLoads = new Map<string, Promise<HTMLImageElement>>()

export const loadImage: ImageLoader = (url) => {
  const cached = imageLoads.get(url)
  if (cached) return cached

  const loading = new Promise<HTMLImageElement>((resolve, reject) => {
    const img = new Image()
    img.decoding = "async"
    img.onload = () => {
      // decode() so the swap never shows a half-painted image.
      img.decode().then(() => resolve(img), () => resolve(img))
    }
    img.onerror = () => reject(new Error("Artwork unavailable"))
    img.src = url
  })
  imageLoads.set(url, loading)
  for (const oldest of imageLoads.keys()) {
    if (imageLoads.size <= 12) break
    imageLoads.delete(oldest)
  }
  void loading.catch(() => { if (imageLoads.get(url) === loading) imageLoads.delete(url) })
  return loading
}

/** Start fetching and decoding a likely next cover without changing the stage. */
export function preloadArtwork(url: string | null | undefined): void {
  if (url) void loadImage(url).catch(() => {})
}

/** Show the skeleton only if a cover takes longer than this; cached covers swap straight in. */
export const SKELETON_DELAY = 120

export function useArtwork(url: string | null, load: ImageLoader = loadImage, skeletonDelay = SKELETON_DELAY): ArtworkState {
  const [state, setState] = useState<ArtworkState>({ shown: null, status: url ? "loading" : "none" })
  const generation = useRef(0)

  useEffect(() => {
    const mine = ++generation.current
    if (!url) {
      themeController.show(REST_THEME)
      // eslint-disable-next-line react-hooks/set-state-in-effect -- the cover follows an external resource
      setState({ shown: null, status: "none" })
      return
    }
    // The previous cover (and its theme) stay put; only a slow load swaps in the skeleton.
    const showSkeleton = () => setState((previous) => (previous.shown === url ? previous : { shown: previous.shown, status: "loading" }))
    let timer = 0
    if (skeletonDelay <= 0) showSkeleton()
    else timer = window.setTimeout(() => { if (mine === generation.current) showSkeleton() }, skeletonDelay)
    load(url).then(
      (img) => {
        if (mine !== generation.current) return
        const palette = extractPalette(img, url)
        themeController.show(palette ? generateTheme(url, palette) : REST_THEME)
        setState({ shown: url, status: "ready" })
      },
      () => {
        if (mine !== generation.current) return
        themeController.show(REST_THEME)
        setState({ shown: null, status: "none" })
      },
    ).finally(() => window.clearTimeout(timer))
    return () => window.clearTimeout(timer)
  }, [url, load, skeletonDelay])

  return state
}
