import { useEffect, useRef } from "react"
import { toast } from "sonner"
import { useLiveInstance } from "@/hooks/use-live-state"
import { appAssetSignature } from "@/lib/app-assets"

const UPDATE_TOAST = "app-update"
const FALLBACK_INTERVAL = 5 * 60_000

export function AppUpdate({ loadedAssets }: { loadedAssets: string | null }) {
  const instance = useLiveInstance()
  const notified = useRef(false)
  useEffect(() => () => {
    if (notified.current) {
      notified.current = false
      toast.dismiss(UPDATE_TOAST)
    }
  }, [])

  useEffect(() => {
    if (!loadedAssets) return
    let request: AbortController | undefined
    let verified = false

    async function check() {
      if (request) return
      const controller = new AbortController()
      request = controller
      const timeout = window.setTimeout(() => controller.abort(), 5_000)
      try {
        const response = await fetch("/", { cache: "no-store", redirect: "error", signal: controller.signal })
        if (!response.ok) return
        const html = await response.text()
        if (controller.signal.aborted) return
        const latest = appAssetSignature(new DOMParser().parseFromString(html, "text/html"))
        if (!latest) return
        verified = true
        if (latest !== loadedAssets && !notified.current) {
          notified.current = true
          toast("Fair Play update available", {
            id: UPDATE_TOAST,
            position: "top-center",
            duration: Infinity,
            dismissible: false,
            action: { label: "Update", onClick: () => window.location.reload() },
          })
        } else if (latest === loadedAssets && notified.current) {
          notified.current = false
          toast.dismiss(UPDATE_TOAST)
        }
      } catch {
        // A deploy restart or offline connection can fail briefly. Check again later.
      } finally {
        window.clearTimeout(timeout)
        request = undefined
      }
    }

    // The Pi restarts the SSE server on deploy. Compare the assets when we
    // see its new instance, since a restart alone needn't change the web build.
    const recover = () => {
      if (!document.hidden && (!instance || !verified)) void check()
    }
    if (instance) void check()
    else recover()
    const interval = instance ? undefined : window.setInterval(recover, FALLBACK_INTERVAL)
    document.addEventListener("visibilitychange", recover)
    window.addEventListener("online", recover)
    return () => {
      request?.abort()
      window.clearInterval(interval)
      document.removeEventListener("visibilitychange", recover)
      window.removeEventListener("online", recover)
    }
  }, [instance, loadedAssets])

  return null
}
