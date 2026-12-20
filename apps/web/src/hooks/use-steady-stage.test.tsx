import { act, renderHook } from "@testing-library/react"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { parsePlayback, parsePlayer } from "@/lib/api/parse"
import { describeStage } from "@/lib/stage"
import { GAP_HOLD, useSteadyStage } from "./use-steady-stage"

const playback = parsePlayback({ enabled: true, mode: "waiting", current: null, message: "", error: "" })
const player = (title: string) =>
  parsePlayer({ status: title ? "play" : "stop", title, artist: "A", album: "", service: "tidal", duration: 200, seek: 0, uri: `tidal://${title}`, volume: 40, albumart: null })
const stageFor = (p: ReturnType<typeof player>) =>
  describeStage({ player: p, playerError: null, serverDown: false, playback, queueLength: 0, identity: null })
const stage = (_kind: string, title: string) => stageFor(player(title === "Nothing on the speakers" ? "" : title))

describe("useSteadyStage", () => {
  beforeEach(() => vi.useFakeTimers())
  afterEach(() => vi.useRealTimers())

  it("holds the last track over a brief gap between tracks", () => {
    const playing = { stage: stage("play", "One"), player: player("One") }
    const { result, rerender } = renderHook(({ s, p, on }) => useSteadyStage(s, p, on), {
      initialProps: { s: playing.stage, p: playing.player, on: true },
    })
    rerender({ s: stage("idle", "Nothing on the speakers"), p: player(""), on: true })
    expect(result.current.stage.title).toBe("One")
    rerender({ s: stage("play", "Two"), p: player("Two"), on: true })
    expect(result.current.stage.title).toBe("Two")
  })

  it("shows a real stop once the hold runs out", () => {
    const { result, rerender } = renderHook(({ s, p, on }) => useSteadyStage(s, p, on), {
      initialProps: { s: stage("play", "One"), p: player("One"), on: true },
    })
    rerender({ s: stage("idle", "Nothing on the speakers"), p: player(""), on: true })
    act(() => { vi.advanceTimersByTime(GAP_HOLD + 10) })
    expect(result.current.stage.kind).toBe("idle")
  })

  it("never holds while the jukebox is off", () => {
    const { result, rerender } = renderHook(({ s, p, on }) => useSteadyStage(s, p, on), {
      initialProps: { s: stage("play", "One"), p: player("One"), on: false },
    })
    rerender({ s: stage("idle", "Nothing on the speakers"), p: player(""), on: false })
    expect(result.current.stage.kind).toBe("idle")
  })
})
