import type { PlayerState } from "@/lib/api/types"

/**
 * How old data may get before the position stops moving. The server holds
 * back updates that only move the position as expected, but sends one at
 * least every two minutes, so older data means it has gone quiet.
 */
export const STALE_AFTER_SECONDS = 150

/** Estimated position: Volumio has no trustworthy source timestamp. */
export class PlaybackClock {
  private player: PlayerState | null = null
  private anchor = 0
  private at = 0
  private correction = 0
  private sequence = -1
  private stream = ""

  update(player: PlayerState, now: number) {
    const identity = `${player.service}:${player.uri || player.title}`
    const previousIdentity = this.player && `${this.player.service}:${this.player.uri || this.player.title}`
    if (player.streamId === this.stream && player.sequence !== undefined && player.sequence <= this.sequence) return
    const age = Math.max(0, player.sampleAgeMs ?? 0) / 1000
    const target = player.status === "stop" ? 0 : player.seek / 1000 + (player.status === "play" ? age : 0)
    const shown = this.position(now)
    const continuous = identity === previousIdentity && player.status === "play" && this.player?.status === "play"
    // Small drift is removed over two seconds. Real seeks and track changes snap.
    this.correction = continuous && Math.abs(shown - target) < 1.5 ? shown - target : 0
    this.anchor = target
    this.at = now
    this.player = player
    this.stream = player.streamId ?? ""
    this.sequence = player.sequence ?? -1
  }

  position(now: number) {
    if (!this.player) return 0
    const elapsed = Math.max(0, (now - this.at) / 1000)
    // Stop extrapolating stale data. Resume only from a fresh snapshot.
    const live = this.player.status === "play" ? Math.min(elapsed, Math.max(0, STALE_AFTER_SECONDS - (this.player.sampleAgeMs ?? 0) / 1000)) : 0
    const value = this.anchor + live + this.correction * Math.max(0, 1 - elapsed / 2)
    return Math.max(0, this.player.duration > 0 ? Math.min(value, this.player.duration) : value)
  }
}
