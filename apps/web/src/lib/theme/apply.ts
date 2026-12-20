/**
 * Puts a Theme on the page.
 *
 * Tokens are written once per artwork change as inline custom properties on
 * <html>, the single theme root. Each token is registered as a typed <color>
 * property, so the browser itself interpolates every surface, border and
 * control colour over THEME_DURATION_MS: no per-frame JavaScript, no React
 * renders. The ambient room crossfades over the same duration and easing, so
 * ground and interface move together. Browsers without registerProperty
 * still get the right colours, just without the tween.
 */
import { TOKEN_NAMES, PRESET_DARK, type Theme } from "./generate"

export const THEME_DURATION_MS = 1400
export const THEME_EASING = "cubic-bezier(0.65, 0, 0.35, 1)"

let registered = false

export function registerThemeProperties(win: Window = window): boolean {
  if (registered) return true
  const cssApi = typeof CSS === "undefined" ? undefined : CSS
  if (!cssApi || typeof cssApi.registerProperty !== "function") return false
  for (const name of TOKEN_NAMES) {
    try {
      cssApi.registerProperty({ name: `--${name}`, syntax: "<color>", inherits: true, initialValue: PRESET_DARK[name] })
    } catch {
      // Already registered (hot reload) or unsupported value: the plain custom property still works.
    }
  }
  const root = win.document.documentElement
  root.style.setProperty("--theme-duration", `${THEME_DURATION_MS}ms`)
  root.style.setProperty("--theme-easing", THEME_EASING)
  root.style.transitionProperty = TOKEN_NAMES.map((name) => `--${name}`).join(", ")
  root.style.transitionDuration = "var(--theme-token-duration, var(--theme-duration))"
  root.style.transitionTimingFunction = "var(--theme-easing)"
  registered = true
  return true
}

/** Write the theme's tokens on the theme root. Only changed values are touched. */
export function applyTokens(theme: Theme, root: HTMLElement = document.documentElement): void {
  for (const name of TOKEN_NAMES) {
    const value = theme.tokens[name]
    if (root.style.getPropertyValue(`--${name}`) !== value) root.style.setProperty(`--${name}`, value)
  }
  root.dataset.room = theme.kind
}

/** Paint a prepared palette into a room layer without changing semantic tokens. */
export function paintRoom(layer: HTMLElement, room: Theme["room"]): void {
  layer.style.setProperty("--amb-base", room.base)
  room.pools.forEach((pool, i) => {
    layer.style.setProperty(`--amb-${i + 1}`, pool.solid)
    layer.style.setProperty(`--amb-${i + 1}-clear`, pool.clear)
  })
}
