import { describe, expect, it } from "vitest"
import type { Identity } from "@/lib/api/types"
import { DEFAULT_POLICY, parsePlaybackPolicy, requestBlock, rightsFor } from "./playback-policy"

const person = (role: Identity["role"], guest = role === "guest"): Identity =>
  ({ id: "p1", name: "Quinn", guest, fullName: "", avatar: "", email: "", role })

describe("playback policy", () => {
  it("falls back to today's behaviour", () => {
    expect(parsePlaybackPolicy({})).toEqual(DEFAULT_POLICY)
    expect(parsePlaybackPolicy({ "queue.perPerson": -3, "playback.maxVolume": 400, "queue.reset": "hourly" })).toEqual(DEFAULT_POLICY)
  })

  it("reads the server's keys", () => {
    const policy = parsePlaybackPolicy({ "queue.perPerson": 3, "playback.maxVolume": 60, "playback.skip": "own", "queue.explicit": false, "queue.reset": "manual" })
    expect(policy).toMatchObject({ perPerson: 3, maxVolume: 60, skip: "own", explicit: false, reset: "manual" })
  })

  it("keeps every right by default", () => {
    for (const identity of [null, person("guest"), person("member"), person("admin")]) {
      expect(rightsFor(identity, DEFAULT_POLICY)).toEqual({ request: true, control: true, skipAny: true, volume: true })
    }
  })

  it("narrows guests and skipping", () => {
    const policy = { ...DEFAULT_POLICY, guestRequests: false, guestPlayback: false, skip: "own" as const }
    expect(rightsFor(person("guest"), policy)).toEqual({ request: false, control: false, skipAny: false, volume: false })
    expect(rightsFor(null, policy).request).toBe(false)
    expect(rightsFor(person("member"), policy)).toEqual({ request: true, control: true, skipAny: false, volume: true })
    expect(rightsFor(person("admin"), policy).skipAny).toBe(true)
    // A signed-in person from a server without roles is a member.
    expect(rightsFor(person(undefined, false), policy).request).toBe(true)
  })

  it("explains a blocked request", () => {
    const all = rightsFor(null, DEFAULT_POLICY)
    expect(requestBlock([{}], DEFAULT_POLICY, all, 40)).toBe("")
    expect(requestBlock([{ explicit: true }], { ...DEFAULT_POLICY, explicit: false }, all, 0)).toBe("Explicit tracks are off")
    expect(requestBlock([{ explicit: true }, {}], { ...DEFAULT_POLICY, explicit: false }, all, 0)).toBe("")
    expect(requestBlock([{}, {}, {}], { ...DEFAULT_POLICY, batch: 2 }, all, 0)).toBe("Up to 2 at a time")
    expect(requestBlock([{}], { ...DEFAULT_POLICY, perPerson: 2 }, all, 2)).toBe("2 waiting is the most")
    expect(requestBlock([{}, {}], { ...DEFAULT_POLICY, perPerson: 2 }, all, 1)).toBe("1 more allowed")
    expect(requestBlock([{}], DEFAULT_POLICY, { ...all, request: false }, 0)).toBe("Requests are off for guests")
  })
})
