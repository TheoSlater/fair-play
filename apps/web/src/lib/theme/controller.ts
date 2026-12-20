/**
 * The single theme root. show(theme) writes the semantic tokens on <html>
 * (the browser tweens them) and tells the ambient room to crossfade to the
 * theme's pools over the same duration, so ground and interface move as one.
 * Same key: nothing happens.
 */
import { applyTokens, registerThemeProperties } from "./apply"
import { REST_THEME, type Theme } from "./generate"

type RoomListener = (theme: Theme) => void

class ThemeController {
  private current: Theme = REST_THEME
  /** The artwork's theme, kept even while artwork colours are switched off. */
  private wanted: Theme = REST_THEME
  private artworkColours = true
  /** A theme tried on for a moment (a vibe under the pointer), over the cover's. */
  private previewing: Theme | null = null
  private listeners = new Set<RoomListener>()

  get theme(): Theme {
    return this.current
  }

  /** The cover's theme (applied unless artwork colours are switched off). */
  show(theme: Theme): void {
    this.wanted = theme
    this.refresh()
  }

  /** Try a theme on over the cover's; null puts the cover's back. */
  preview(theme: Theme | null): void {
    this.previewing = theme
    this.refresh()
  }

  /** Settings: tint the interface with the cover, or keep the preset's resting theme. */
  setArtworkColours(enabled: boolean): void {
    this.artworkColours = enabled
    this.refresh()
  }

  private refresh(): void {
    if (!this.artworkColours) this.apply(REST_THEME)
    else this.apply(this.previewing ?? this.wanted)
  }

  private apply(theme: Theme): void {
    if (theme.key === this.current.key) return
    this.current = theme
    if (typeof document !== "undefined") {
      registerThemeProperties()
      applyTokens(theme)
    }
    this.listeners.forEach((listener) => listener(theme))
  }

  rest(): void {
    this.show(REST_THEME)
  }

  /** The room subscribes; it is painted immediately with the current theme. */
  subscribe(listener: RoomListener): () => void {
    this.listeners.add(listener)
    listener(this.current)
    return () => this.listeners.delete(listener)
  }

  /** Tests only. */
  reset(): void {
    this.current = REST_THEME
    this.wanted = REST_THEME
    this.previewing = null
    this.artworkColours = true
    this.listeners.clear()
  }
}

export const themeController = new ThemeController()
