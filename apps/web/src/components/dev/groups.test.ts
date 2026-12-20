import { describe, expect, it } from "vitest"
import { groupEvents, interval } from "./groups"
import type { TraceEvent } from "./model"

let id = 0
const ev = (at: number, trace: string, label: string, more: Partial<TraceEvent> = {}): TraceEvent => ({
  id: ++id, at, kind: "data", from: "engine", to: "live", label, trace, person: "", ms: null, span: 0, phase: "", detail: {}, ...more,
})

const healthCheck = (at: number, trace: string, items: number) => [
  ev(at, trace, "Health check, no state for 15s", { from: "engine", to: "engine", kind: "volumio" }),
  ev(at + 0.01, trace, "socket emit getState", { to: "volumio", kind: "volumio" }),
  ev(at + 0.02, trace, `pushQueue ${items} items`, { from: "volumio", to: "engine", kind: "volumio" }),
  ev(at + 0.03, trace, "Save playback state", { to: "db" }),
]

describe("grouping trace events by cause", () => {
  it("groups a cause with everything it led to, named after the person's request", () => {
    const rows = groupEvents([
      ev(1, "a", "socket emit play", { to: "volumio" }),
      ev(1.2, "a", "200 POST /api/playback", { from: "browsers", to: "api", person: "Ed", ms: 300 }),
      ev(1.3, "b", "pushState status", { from: "volumio", to: "engine" }),
    ])
    expect(rows.map((r) => r.root.label)).toEqual(["pushState status", "200 POST /api/playback"])
    expect(rows[1].events.map((e) => e.label)).toEqual(["200 POST /api/playback", "socket emit play"])
  })

  it("orders a state push by when it arrived, not by its round trip", () => {
    const [row] = groupEvents([
      ev(10, "h", "Health check, no state for 15s", { from: "engine", to: "engine" }),
      ev(10.01, "h", "socket emit getState", { to: "volumio" }),
      ev(10.2, "h", "pushState", { from: "volumio", to: "engine", ms: 900 }),
    ])
    expect(row.events.map((e) => e.label)).toEqual(["Health check, no state for 15s", "socket emit getState", "pushState"])
  })

  it("folds repeats of the same steps into one row with a count, even with others between", () => {
    const rows = groupEvents([
      ...healthCheck(0, "h1", 3),
      ev(5, "r1", "200 GET /api/diagnostics", { from: "browsers", to: "api", person: "Ed" }),
      ...healthCheck(15, "h2", 4),
      ev(20, "r2", "200 GET /api/diagnostics", { from: "browsers", to: "api", person: "Ed" }),
      ...healthCheck(30, "h3", 4),
    ])
    expect(rows).toHaveLength(2)
    expect(rows[0].root.label).toBe("Health check, no state for 15s")
    expect(rows[0].repeats).toBe(3)
    expect(rows[0].key).toBe("h3")
    expect(interval(rows[0].times)).toBe(15)
    expect(rows[1].repeats).toBe(2)
  })

  it("keeps different people's same request apart, and joins untraced stragglers to the cause just before", () => {
    const rows = groupEvents([
      ev(1, "a", "200 GET /api/queue", { from: "browsers", to: "api", person: "Ed" }),
      ev(1.1, "", "Publish queue"),
      ev(2, "b", "200 GET /api/queue", { from: "browsers", to: "api", person: "Priya" }),
      ev(9, "", "Publish player"),
    ])
    expect(rows.map((r) => [r.root.person, r.events.length])).toEqual([["", 1], ["Priya", 1], ["Ed", 2]])
  })
})
