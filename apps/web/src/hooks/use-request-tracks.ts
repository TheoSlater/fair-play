/** Request tracks in order, with the legacy wording. Asks for a name first and continues after joining. */
import { useCallback } from "react"
import { toast } from "sonner"
import type { Track } from "@/lib/api/types"
import { useRecordingConfirmation } from "@/providers/recording-confirmation"
import { useIdentity } from "@/providers/identity"
import { useSettings } from "@/providers/settings"
import type { Placement } from "@/lib/settings"
import { usePlaybackPolicy } from "./use-playback-policy"
import { useAddTracks } from "./use-server"

export function addedMessage(tracks: Track[], playbackEnabled: boolean, from = "", placement: Placement = "end"): string {
  const what = tracks.length === 1 ? `“${tracks[0].title}”` : `${tracks.length} tracks${from ? ` from “${from}”` : ""}, in order`
  const where = placement === "start" ? ", ahead of your other requests" : ""
  return `Added ${what}${where}.${playbackEnabled ? "" : " Start the jukebox to play the queue."}`
}

export function useRequestTracks() {
  const { withName } = useIdentity()
  const { settings } = useSettings()
  const placement = settings.placement
  const confirm = useRecordingConfirmation()
  const mutation = useAddTracks()
  const { mutateAsync } = mutation
  const { explicit } = usePlaybackPolicy()

  const send = useCallback(async (chosen: Track[], from = ""): Promise<boolean> => {
    // With explicit tracks off, the rest of a batch still goes in.
    const tracks = explicit ? chosen : chosen.filter((track) => !track.explicit)
    if (tracks.length === 0) return false
    try {
      if (!await confirm(tracks)) return false
      const queue = await mutateAsync({ tracks, confirmed: true, placement })
      // The queue may be behind the search sheet, so say what changed.
      toast(addedMessage(tracks, queue.playbackEnabled, from, placement))
      return true
    } catch (error) {
      toast(error instanceof Error ? error.message : "Those tracks weren’t added.")
      return false
    }
  }, [mutateAsync, confirm, placement, explicit])

  /** Resolves true once the tracks are queued now; false if it failed or is waiting for a name. */
  const request = useCallback((tracks: Track[], from = ""): Promise<boolean> =>
    new Promise((resolve) => {
      const ranNow = withName(() => { void send(tracks, from).then(resolve) })
      if (!ranNow) resolve(false)
    }), [send, withName])

  return { request, pending: mutation.isPending }
}
