import { describe, expect, it } from "vitest"
import { ApiError } from "./api/client"
import { parsePlayback, parsePlayer } from "./api/parse"
import type { PlaybackState } from "./api/types"
import { describeStage, type StageInput } from "./stage"
import { track, person } from "@/test/fetch"

const player = (extra: Record<string, unknown> = {}) =>
  parsePlayer({ status: "play", title: "Night Ferry", artist: "The Halyards", album: "Blue Hour", service: "tidal", duration: 274, seek: 0, uri: "tidal://song/2001", volume: 40, albumart: "/api/art?x", ...extra })
const off = parsePlayback({ enabled: false, mode: "off", current: null, message: "Start the jukebox to play requests.", error: "" })
const input = (overrides: Partial<StageInput> = {}): StageInput => ({ player: player(), playerError: null, serverDown: false, playback: off, queueLength: 0, identity: null, ...overrides })

describe("describeStage", () => {
  it("is loading before the first answer", () => {
    expect(describeStage(input({ player: null }))).toMatchObject({ kind: "loading", title: "Tuning in" })
  })

  it("separates Fair Play being down from Volumio being down", () => {
    expect(describeStage(input({ player: null, serverDown: true })).title).toBe("Fair Play is unreachable")
    expect(describeStage(input({ player: null, playerError: new ApiError("x", "http", 502, "volumio_unreachable") })).title).toBe("Volumio isn’t answering")
    expect(describeStage(input({ player: null, playerError: new ApiError("Broken", "http", 500, "server_error") }))).toMatchObject({ title: "Couldn’t read the player", artist: "Broken" })
  })

  it("describes playing and paused tracks", () => {
    expect(describeStage(input())).toMatchObject({ kind: "play", state: "Playing", source: "Tidal", art: "/api/art?x", documentTitle: "Night Ferry by The Halyards" })
    expect(describeStage(input({ player: player({ status: "pause" }) })).state).toBe("Paused")
  })

  it("marks the playing request explicit only when its source said so", () => {
    const current = (explicit?: boolean) => ({ id: 1, person: "p", name: "Sam", observed: true, track: { ...track(1), uri: "tidal://song/2001", title: "Night Ferry", ...(explicit ? { explicit } : {}) } })
    const playing: PlaybackState = { ...off, enabled: true, mode: "playing", current: current(true) }
    expect(describeStage(input({ playback: playing })).explicit).toBe(true)
    expect(describeStage(input({ playback: { ...playing, current: current() } })).explicit).toBe(false)
    expect(describeStage(input()).explicit).toBe(false)
  })

  it("explains an idle player with the queue length", () => {
    const idle = player({ title: "", status: "stop" })
    expect(describeStage(input({ player: idle })).artist).toBe("Add a track and it plays next.")
    expect(describeStage(input({ player: idle, queueLength: 1 })).artist).toBe("1 request is waiting.")
    expect(describeStage(input({ player: idle, queueLength: 3 })).artist).toBe("3 requests are waiting.")
    const starting: PlaybackState = { ...off, enabled: true, mode: "starting" }
    expect(describeStage(input({ player: idle, playback: starting }))).toMatchObject({ kind: "loading", state: "Loading", title: "Starting the next request" })
  })

  it("shows the pending request while Volumio still reports the previous stopped track", () => {
    const playback: PlaybackState = { ...off, enabled: true, mode: "starting", current: { id: 1, person: "p", name: "Sam", observed: false, track: { ...track(9), art: "/api/art?new", title: "Next recording" } } }
    expect(describeStage(input({ playback, player: player({ status: "stop" }) }))).toMatchObject({ kind: "loading", title: "Next recording", state: "Loading", art: "/api/art?new", requester: "Sam" })
    expect(describeStage(input({ playback: { ...playback, mode: "playing", current: { id: 1, person: "p", name: "Sam", observed: true, track: { ...track(9), art: "/api/art?new", title: "Next recording" } } }, player: player({ status: "stop" }) })).kind).toBe("loading")
  })

  it("uses the overline for loading without adding a message row, while keeping errors visible", () => {
    const playback: PlaybackState = { ...off, enabled: true, mode: "starting", message: "Loading Night Ferry…" }
    expect(describeStage(input({ playback }))).toMatchObject({ state: "Loading", message: "" })
    expect(describeStage(input({ playback: { ...playback, error: "Connection failed" } }))).toMatchObject({ message: "Connection failed", messageTone: "error" })
  })

  it("flags playback from another device and what Start will do", () => {
    const stage = describeStage(input({ player: player({ volatile: true }) }))
    expect(stage).toMatchObject({ kind: "external", state: "Playing on another device" })
    expect(stage.message).toContain("Starting replaces it with the queue")
  })

  it("names the requester only for the request Volumio is really playing", () => {
    const current = { id: 1, person: "me", name: "Alex", track: track(2001, { uri: "tidal://song/2001", title: "Night Ferry" }), observed: true }
    const playing: PlaybackState = { enabled: true, mode: "playing", current, message: "", error: "" }
    expect(describeStage(input({ playback: playing, identity: person("me", "Alex") })).requester).toBe("You")
    expect(describeStage(input({ playback: playing })).requester).toBe("Alex")
    expect(describeStage(input({ playback: { ...playing, current: { ...current, observed: false } } })).requester).toBeNull()
  })

  it("hides the start hint the button already gives, but shows errors", () => {
    expect(describeStage(input()).message).toBe("")
    expect(describeStage(input({ playback: { ...off, error: "Couldn’t play X." } }))).toMatchObject({ message: "Couldn’t play X.", messageTone: "error" })
    expect(describeStage(input({ player: null, playback: { ...off, enabled: true } })).message).toBe("The jukebox resumes when the player is back.")
  })

  it("falls back to the request's own artwork when Volumio has none", () => {
    const current = { id: 1, person: "me", name: "Alex", track: track(2001, { uri: "tidal://song/2001", title: "Night Ferry", art: "/api/art?req" }), observed: true }
    const stage = describeStage(input({ player: player({ albumart: null }), playback: { enabled: true, mode: "playing", current, message: "", error: "" } }))
    expect(stage.art).toBe("/api/art?req")
  })
})
