import { describe, expect, it } from "vitest"
import { parseQueue } from "./api/parse"
import { constrain, moveMine, myOrder, placeMine, sameOrder } from "./reorder"
import { queueBody, track } from "@/test/fetch"

// Server order: A1 B1 A2 B2 A3 (Alice's ids 1,3,5; Bob's 2,4)
const queue = parseQueue(queueBody({ queue: [
  { id: 1, person: "alice", name: "Alice", track: track(1) },
  { id: 2, person: "bob", name: "Bob", track: track(2) },
  { id: 3, person: "alice", name: "Alice", track: track(3) },
  { id: 4, person: "bob", name: "Bob", track: track(4) },
  { id: 5, person: "alice", name: "Alice", track: track(5) },
] })).queue
const ids = (q: typeof queue) => q.map((e) => e.id)

describe("reordering my own requests", () => {
  it("moves only my entries, into my own places", () => {
    expect(ids(placeMine(queue, "alice", [5, 1, 3]))).toEqual([5, 2, 1, 4, 3])
  })

  it("ignores an order that isn't exactly my entries", () => {
    expect(placeMine(queue, "alice", [5, 1])).toBe(queue)
    expect(placeMine(queue, "alice", [5, 1, 2])).toBe(queue)
    expect(placeMine(queue, "alice", [5, 5, 1])).toBe(queue)
  })

  it("turns a free drag proposal into a constrained one", () => {
    // Motion proposes dragging A3 to the top, pushing Bob's rows down; Bob's rows must stay put.
    const proposed = [queue[4], queue[0], queue[1], queue[2], queue[3]]
    expect(ids(constrain(queue, proposed, "alice"))).toEqual([5, 2, 1, 4, 3])
  })

  it("steps one of mine up or down for keyboard reordering", () => {
    expect(ids(moveMine(queue, "alice", 3, -1))).toEqual([3, 2, 1, 4, 5])
    expect(ids(moveMine(queue, "alice", 3, 1))).toEqual([1, 2, 5, 4, 3])
    expect(moveMine(queue, "alice", 1, -1)).toBe(queue)
    expect(moveMine(queue, "alice", 2, 1)).toBe(queue) // not mine
  })

  it("compares orders by id", () => {
    expect(myOrder(queue, "bob")).toEqual([2, 4])
    expect(sameOrder(queue, placeMine(queue, "alice", [1, 3, 5]))).toBe(true)
    expect(sameOrder(queue, placeMine(queue, "alice", [3, 1, 5]))).toBe(false)
  })
})
