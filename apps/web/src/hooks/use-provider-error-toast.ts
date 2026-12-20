import { useEffect } from "react"
import { toast } from "sonner"
import type { PlaybackState } from "@/lib/api/types"
import { sourceName } from "@/lib/format"

const PROVIDER_TOAST = "playback-provider-error"

export function useProviderErrorToast(issue: PlaybackState["providerIssue"]) {
  const { service, message } = issue ?? {}
  useEffect(() => {
    if (!message) {
      toast.dismiss(PROVIDER_TOAST)
      return
    }
    toast.error(`${sourceName(service ?? "")} playback failed`, {
      id: PROVIDER_TOAST,
      description: message,
      duration: Infinity,
      richColors: true,
      closeButton: true,
    })
  }, [service, message])
}
