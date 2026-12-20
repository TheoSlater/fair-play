import { describe, expect, it } from "vitest"
import { fieldValue, parseEngineStats } from "./VibeEngine"

describe("TIDAL field diagnostics", () => {
  it("calls a field withheld when TIDAL left it out of every track", () => {
    expect(fieldValue({ absent: 20 }, 20)).toBe("Withheld")
    expect(fieldValue({ absent: 4, empty: 6, set: 10 }, 20)).toBe("10 of 20")
    expect(fieldValue(undefined, 5)).toBe("0 of 5")
  })

  it("reads the tier and field counts", () => {
    const stats = parseEngineStats({ tidal: { configured: true, scope: "linked", tier: "THIRD_PARTY", sampled: 3, fields: { bpm: { absent: 3 } } } })
    expect(stats.tidal.tier).toBe("THIRD_PARTY")
    expect(stats.tidal.fields.bpm).toEqual({ absent: 3 })
    expect(stats.tidal.sampled).toBe(3)
  })
})
