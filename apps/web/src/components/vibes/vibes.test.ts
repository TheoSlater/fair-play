import { describe, expect, it } from "vitest"
import { parsePlayback, parsePlayer, parseQueue, parseVibes } from "@/lib/api/parse"
import { describeStage } from "@/lib/stage"
import { track } from "@/test/fetch"
import { vibeBlendAt } from "./theme"
import { vibeBlocked, vibeTiming } from "./VibeControl"

const player = (extra: Record<string, unknown> = {}) =>
  parsePlayer({ status: "stop", title: "", artist: "", album: "", service: "mpd", duration: 0, seek: 0, uri: "", volume: 40, albumart: null, ...extra })
const queue = (extra: Record<string, unknown> = {}) => parseQueue({ queue: [], playback: { enabled: false, mode: "off" }, ...extra })

describe("vibes", () => {
  it("blends from the current fractional position through either carousel seam", () => {
    expect(vibeBlendAt(4.75, 5)).toEqual({ from: 4, to: 0, fraction: 0.75, lowerSlot: 0 })
    expect(vibeBlendAt(5, 5)).toEqual({ from: 0, to: 1, fraction: 0, lowerSlot: 1 })
    expect(vibeBlendAt(-0.25, 5)).toEqual({ from: 4, to: 0, fraction: 0.75, lowerSlot: 1 })
    expect(vibeBlendAt(20, 1)).toMatchObject({ from: 0, to: 0 })
  })

  it("parses the cards and the vibe in play", () => {
    expect(parseVibes({ vibes: [{ name: "Soul", count: 4, examples: [{ title: "A", artist: "B" }] }, { name: "", count: 1 }] }))
      .toEqual([{ name: "Soul", count: 4, examples: [{ title: "A", artist: "B" }] }])
    const playback = parsePlayback({ enabled: true, mode: "playing", vibe: { name: "Soul" }, current: { id: 0, person: "", name: "Soul", vibe: "Soul", observed: true, track: track(1) } })
    expect(playback.vibe).toBe("Soul")
    expect(playback.current?.vibe).toBe("Soul")
    expect(parsePlayback({ enabled: true, mode: "waiting" }).vibe).toBeNull()
  })

  it("credits a vibe track to the vibe, not a requester", () => {
    const current = { id: 0, person: "", name: "Soul", vibe: "Soul", observed: true, track: track(2001, { uri: "tidal://song/2001", title: "Night Ferry" }) }
    const stage = describeStage({
      player: player({ status: "play", title: "Night Ferry", uri: "tidal://song/2001", service: "tidal" }), playerError: null, serverDown: false,
      playback: { enabled: true, mode: "playing", current, vibe: "Soul", message: "", error: "" }, queueLength: 0, identity: null,
    })
    expect(stage).toMatchObject({ vibe: "Soul", requester: null })
  })

  it("says when a chosen vibe would start", () => {
    const idle = parsePlayback({ enabled: false, mode: "off" })
    expect(vibeTiming(idle, queue())).toBe("now")
    expect(vibeTiming(parsePlayback({ enabled: true, mode: "waiting" }), queue())).toBe("now")
    const playing = parsePlayback({ enabled: true, mode: "playing", current: { id: 3, person: "p", name: "Sam", observed: true, track: track(1) } })
    expect(vibeTiming(playing, queue())).toBe("after-track")
    expect(vibeTiming(parsePlayback({ enabled: true, mode: "autoplay" }), queue({ autoplay: { status: "playing" } }))).toBe("after-track")
    expect(vibeTiming(playing, queue({ queue: [{ id: 4, person: "p", name: "Sam", track: track(2) }] }))).toBe("when-clear")
  })

  it("leaves playback from another device alone", () => {
    const off = parsePlayback({ enabled: false, mode: "off" })
    expect(vibeBlocked(off, player())).toBeNull()
    expect(vibeBlocked(off, player({ status: "play", title: "Someone’s mix" }))).toBe("Something else is playing on the speakers.")
    expect(vibeBlocked(parsePlayback({ enabled: true, mode: "playing" }), player({ status: "play", title: "Ours" }))).toBeNull()
    expect(vibeBlocked(off, null)).toBe("The player isn’t answering.")
  })
})
