/** Playback policy endpoints. Policy settings go through lib/api/settings.ts. */
import { request } from "./client"
import { parseQueue } from "./parse"

export const playbackApi = {
  /** Starts a new queue session now (queue.manage). */
  resetQueue: () => request("/api/queue/reset", parseQueue, { body: {} }),
}
