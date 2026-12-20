/**
 * The playback policy as the interface needs it: the instance's policy (kept
 * live by the settings stream), what you may do under it, and the queue reset
 * for the admin Playback section.
 */
import { useMutation, useQueryClient } from "@tanstack/react-query"
import { useMemo } from "react"
import { playbackApi } from "@/lib/api/playback"
import type { Track } from "@/lib/api/types"
import { requestBlock, rightsFor, type PlaybackPolicy, type PlaybackRights } from "@/lib/playback-policy"
import { useIdentity } from "@/providers/identity"
import { useInstance } from "./use-instance"
import { keys, useQueueQuery } from "./use-server"

export function usePlaybackPolicy(): PlaybackPolicy {
  return useInstance().playback
}

export function usePlaybackRights(): PlaybackRights {
  const policy = usePlaybackPolicy()
  const { identity } = useIdentity()
  return useMemo(() => rightsFor(identity, policy), [identity, policy])
}

/** How many of your requests wait in the queue. */
export function useMyWaiting(): number {
  const { identity } = useIdentity()
  const { data } = useQueueQuery()
  const id = identity?.id
  return useMemo(() => (id && data ? data.queue.filter((entry) => entry.person === id).length : 0), [data, id])
}

/** Why these tracks can't be requested now, or "". */
export function useRequestBlock(tracks: readonly Pick<Track, "explicit">[]): string {
  const policy = usePlaybackPolicy()
  const rights = usePlaybackRights()
  const waiting = useMyWaiting()
  return requestBlock(tracks, policy, rights, waiting)
}

export const ADMIN_SETTINGS_KEY = ["admin-settings"] as const

/** Starts the queue afresh (queue.manage). */
export function useResetQueue() {
  const client = useQueryClient()
  return useMutation({
    mutationFn: () => playbackApi.resetQueue(),
    onSuccess: (queue) => client.setQueryData(keys.queue, queue),
  })
}
