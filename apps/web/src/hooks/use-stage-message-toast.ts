/**
 * The player's one-line message (an error, or who is in control) as a
 * persistent toast rather than a line on the stage, so the player never
 * reflows. It stays until the message changes or clears, or until it is
 * dismissed; a dismissed message doesn't return until a different one shows.
 */
import { useEffect, useRef } from "react"
import { toast } from "sonner"
import type { StageModel } from "@/lib/stage"

const STAGE_TOAST = "stage-message"

export function useStageMessageToast(message: StageModel["message"], tone: StageModel["messageTone"]) {
  const shown = useRef("")
  const dismissed = useRef("")
  useEffect(() => {
    shown.current = message
    if (!message) {
      dismissed.current = ""
      toast.dismiss(STAGE_TOAST)
      return
    }
    if (dismissed.current === message) return
    dismissed.current = ""
    const options = {
      id: STAGE_TOAST,
      duration: Infinity,
      closeButton: true,
      // Only a dismissal of the message still showing counts.
      onDismiss: () => { if (shown.current === message) dismissed.current = message },
    }
    if (tone === "error") toast.error(message, { ...options, richColors: true })
    else toast(message, options)
  }, [message, tone])
}
