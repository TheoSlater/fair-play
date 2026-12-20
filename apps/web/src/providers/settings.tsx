/**
 * Preferences for this browser. Applies the colour and motion settings at the
 * theme root, and owns Motion's reduced-motion mode, so the whole app follows
 * them without passing anything down.
 */
import { MotionConfig } from "motion/react"
import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from "react"
import { themeController } from "@/lib/theme/controller"
import { loadSettings, saveSettings, type Settings } from "@/lib/settings"

interface SettingsContextValue {
  settings: Settings
  update: (changes: Partial<Settings>) => void
}

const SettingsContext = createContext<SettingsContextValue | null>(null)

export function SettingsProvider({ children, initial = loadSettings() }: { children: ReactNode; initial?: Settings }) {
  const [settings, setSettings] = useState(initial)

  const update = useCallback((changes: Partial<Settings>) => {
    setSettings((previous) => {
      const next = { ...previous, ...changes }
      saveSettings(next)
      return next
    })
  }, [])

  useEffect(() => { themeController.setArtworkColours(settings.artworkColours) }, [settings.artworkColours])
  useEffect(() => {
    // index.css reads this to stop the colour tween, room crossfade and shimmer.
    if (settings.motion === "reduce") document.documentElement.dataset.motion = "reduce"
    else delete document.documentElement.dataset.motion
  }, [settings.motion])

  const value = useMemo(() => ({ settings, update }), [settings, update])
  return (
    <SettingsContext.Provider value={value}>
      <MotionConfig reducedMotion={settings.motion === "reduce" ? "always" : "user"}>{children}</MotionConfig>
    </SettingsContext.Provider>
  )
}

export function useSettings(): SettingsContextValue {
  const value = useContext(SettingsContext)
  if (!value) throw new Error("useSettings must be used inside SettingsProvider")
  return value
}
