import { describe, expect, it } from "vitest"
import { wholeRows } from "./use-grid-columns"

describe("wholeRows", () => {
  it("drops a ragged last row", () => {
    expect(wholeRows(8, 3)).toBe(6)
    expect(wholeRows(8, 4)).toBe(8)
    expect(wholeRows(8, 5)).toBe(5)
  })
  it("keeps everything when there's less than one row, or one column", () => {
    expect(wholeRows(2, 3)).toBe(2)
    expect(wholeRows(7, 1)).toBe(7)
    expect(wholeRows(7, 0)).toBe(7)
  })
})
