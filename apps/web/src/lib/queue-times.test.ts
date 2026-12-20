import { describe, expect, it } from "vitest"
import type { QueueEntry } from "@/lib/api/types"
import { queueLength, startTimes, startsIn } from "./queue-times"

const entry = (id: number, duration: number, service = "tidal"): QueueEntry => ({
  id, person: "p", name: "P", track: { uri: `u${id}`, service, source: "", title: `Song ${id}`, artist: "", album: "", duration, art: "" },
})
const none = () => false

describe("queue start times", () => {
  it("adds each track's length to what's left of the current one", () => {
    const times = startTimes([entry(1, 120), entry(2, 180), entry(3, 60)], none, 30)
    expect(times.map((t) => t?.seconds)).toEqual([30, 150, 330])
    expect(times.every((t) => t?.approx === false)).toBe(true)
  })

  it("estimates an unknown length with the median and marks later times approximate", () => {
    const times = startTimes([entry(1, 100), entry(2, 0), entry(3, 300), entry(4, 200)], none, 0)
    expect(times.map((t) => t?.seconds)).toEqual([0, 100, 300, 600])
    expect(times.map((t) => t?.approx)).toEqual([false, false, true, true])
    expect(times[3] && startsIn(times[3])).toBe("in ~10 min")
    expect(queueLength([entry(1, 100), entry(2, 0)], none)).toEqual({ seconds: 200, approx: true })
  })

  it("skips held tracks, which wait without adding time", () => {
    const held = (e: QueueEntry) => e.track.service === "spop"
    const times = startTimes([entry(1, 120, "spop"), entry(2, 180)], held, 0)
    expect(times).toEqual([null, { seconds: 0, approx: false }])
    expect(times[1] && startsIn(times[1])).toBe("next")
  })
})
