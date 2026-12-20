import { describe, expect, it } from "vitest"
import { PlaybackClock } from "./playback-clock"
import { parsePlayer } from "./api/parse"

const sample = (data = {}) => parsePlayer({ status: "play", uri: "track:1", service: "tidal", duration: 3600, seek: 10000, sequence: 1, streamId: "a", ...data })
describe("monotonic playback clock", () => {
  it("interpolates continuous playback and clamps at duration", () => {
    const clock = new PlaybackClock(); clock.update(sample({ duration: 20 }), 0)
    expect(clock.position(1500)).toBe(11.5)
    expect(clock.position(15000)).toBe(20)
  })
  it("freezes paused playback and resumes from the authoritative position", () => {
    const clock = new PlaybackClock(); clock.update(sample(), 0)
    clock.update(sample({ status: "pause", seek: 12000, sequence: 2 }), 2000)
    expect(clock.position(9000)).toBe(12)
    clock.update(sample({ seek: 12000, sequence: 3 }), 9000)
    expect(clock.position(10000)).toBe(13)
  })
  it("snaps forward and backward seeks immediately", () => {
    const clock = new PlaybackClock(); clock.update(sample(), 0)
    clock.update(sample({ seek: 50000, sequence: 2 }), 1000)
    expect(clock.position(1000)).toBe(50)
    clock.update(sample({ seek: 3000, sequence: 3 }), 1500)
    expect(clock.position(1500)).toBe(3)
  })
  it("resets on a new track even when its position is nearby", () => {
    const clock = new PlaybackClock(); clock.update(sample(), 0)
    clock.update(sample({ uri: "track:2", seek: 1000, sequence: 2 }), 1000)
    expect(clock.position(1000)).toBe(1)
  })
  it("smoothly removes small drift without periodic jumps", () => {
    const clock = new PlaybackClock(); clock.update(sample(), 0)
    clock.update(sample({ seek: 11500, sequence: 2 }), 2000)
    expect(clock.position(2000)).toBe(12)
    expect(clock.position(2500)).toBe(12.375)
    expect(clock.position(3000)).toBe(12.75)
  })
  it("accounts for measured backend snapshot age, with no fixed network correction", () => {
    const clock = new PlaybackClock(); clock.update(sample({ sampleAgeMs: 400 }), 0)
    expect(clock.position(0)).toBe(10.4)
  })
  it("ignores older and duplicate snapshots but accepts a new server instance", () => {
    const clock = new PlaybackClock(); clock.update(sample({ sequence: 4 }), 0)
    clock.update(sample({ sequence: 3, seek: 50000 }), 1000)
    clock.update(sample({ sequence: 4, seek: 50000 }), 1000)
    expect(clock.position(1000)).toBe(11)
    clock.update(sample({ streamId: "b", seek: 50000 }), 1000)
    expect(clock.position(1000)).toBe(50)
  })
  it("uses elapsed monotonic time after background restoration and freezes stale data", () => {
    const clock = new PlaybackClock(); clock.update(sample(), 0)
    expect(clock.position(20000)).toBe(30)
    expect(clock.position(90000)).toBe(100) // held-back updates leave data a while unrefreshed
    expect(clock.position(400000)).toBe(160)
  })
  it("handles missing duration, long sessions, stop and rapid snapshots", () => {
    const clock = new PlaybackClock(); clock.update(sample({ duration: 0 }), 0)
    expect(clock.position(1000)).toBe(11)
    for (let i=2; i<10; i++) clock.update(sample({ sequence: i, seek: 10000+i*10 }), i*10)
    expect(Number.isFinite(clock.position(1000))).toBe(true)
    clock.update(sample({ status: "stop", sequence: 10 }), 1000)
    expect(clock.position(1000)).toBe(0)
  })
})
