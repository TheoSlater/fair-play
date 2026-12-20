import { render, screen, waitFor, within } from "@testing-library/react"
import userEvent from "@testing-library/user-event"
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import { DEFAULT_INSTANCE, setCurrentInstance } from "@/lib/instance"
import { parseRecord } from "@/lib/api/parse"
import type { RecordDeck } from "@/lib/api/types"
import { mockFetch } from "@/test/fetch"
import { renderWith } from "@/test/render"
import { CHAPTER_NAMES, knownKind, renderCard } from "./cards"
import { chooser, clock, fraction, percent, rangeLed, rangeTitle } from "./copy"
import fixture from "./deck.fixture.json"
import { RecordLauncher, presets } from "./RecordLauncher"

// An instance set up the way the fixture's was: British dates on London's clock.
beforeEach(() => setCurrentInstance({ ...DEFAULT_INSTANCE, room: "office", locale: "en-GB", timezone: "Europe/London" }))
afterEach(() => { vi.unstubAllGlobals(); setCurrentInstance(DEFAULT_INSTANCE) })

const deck: RecordDeck = parseRecord(fixture)

describe("copy", () => {
  it("follows the instance's language", () => {
    setCurrentInstance({ ...DEFAULT_INSTANCE, locale: "en-US" })
    expect(rangeTitle("2026-12-04", "2026-12-04")).toBe("Friday, December 4")
  })

  it("names a range the way people say it", () => {
    expect(rangeTitle("2026-12-04", "2026-12-04")).toBe("Friday 4 December")
    expect(rangeTitle("2026-11-01", "2026-11-30")).toBe("November 2026")
    expect(rangeTitle("2026-01-01", "2026-12-31")).toBe("2026")
    expect(rangeTitle("2026-11-11", "2026-12-07")).toBe("11 Nov – 7 Dec")
    expect(rangeLed("2026-11-01", "2026-11-30")).toBe("NOV\n2026")
    expect(rangeLed("2026-12-04", "2026-12-04")).toBe("DEC 4")
  })

  it("rounds shares into words and hours into clock times", () => {
    expect(percent(0.314)).toBe("31%")
    expect(percent(0.004)).toBe("0.4%")
    expect(fraction(0.66)).toBe("Two in three")
    expect(fraction(0.42)).toBe("42%")
    expect(clock(9)).toBe("9am")
    expect(clock(12)).toBe("midday")
    expect(clock(15)).toBe("3pm")
  })

  it("picks the same wording for the same deck and card, and varies between cards", () => {
    const a = chooser(42, "top-artist")
    expect(a("x", "y", "z")).toBe(chooser(42, "top-artist")("x", "y", "z"))
    const picks = new Set(["cover", "airtime", "opener", "genres", "twins", "badges"].map((kind) => chooser(42, kind)("x", "y", "z")))
    expect(picks.size).toBeGreaterThan(1)
  })

  it("counts presets in office days", () => {
    const ranges = Object.fromEntries(presets("2026-12-07"))
    expect(ranges["This week"]).toEqual({ from: "2026-12-07", to: "2026-12-07" })
    expect(ranges["Last month"]).toEqual({ from: "2026-11-01", to: "2026-11-30" })
    expect(ranges.Yesterday).toEqual({ from: "2026-12-06", to: "2026-12-06" })
  })
})

describe("cards", () => {
  it("draws every kind the server sends", () => {
    expect(deck.cards.length).toBeGreaterThan(30)
    for (const card of deck.cards) {
      expect(knownKind(card.kind), card.kind).toBe(true)
      const { unmount, container } = render(<>{renderCard(card, deck)}</>)
      expect(container.textContent?.length, card.kind).toBeGreaterThan(0)
      unmount()
    }
    expect(Object.keys(CHAPTER_NAMES)).toEqual(deck.chapters)
  })

  it("says why the busiest day stood out", () => {
    const card = deck.cards.find((c) => c.kind === "busiest-day")
    if (!card) throw new Error("no busiest-day card")
    render(<>{renderCard(card, deck)}</>)
    expect(screen.getByText("Friday 4 December")).toBeInTheDocument()
    expect(screen.getByText(/A normal day is about 75\./)).toBeInTheDocument()
  })

  it("skips a kind it doesn't know", () => {
    expect(renderCard({ id: "x", kind: "from-the-future", chapter: "office", score: 1, data: {} }, deck)).toBeNull()
  })
})

describe("story", () => {
  it("opens today's story from developer tools and moves through it", async () => {
    const { calls } = mockFetch({ "GET /api/record": () => ({ body: fixture }) })
    renderWith(<RecordLauncher />)
    await userEvent.click(screen.getByRole("button", { name: "Today" }))
    const story = await screen.findByRole("dialog", { name: /^Track Record, / })
    await waitFor(() => expect(within(story).getByText("Fair Play presents")).toBeInTheDocument())
    expect(calls.find((c) => c.path.startsWith("/api/record?"))?.path).toMatch(/^\/api\/record\?from=\d{4}-\d{2}-\d{2}&to=\d{4}-\d{2}-\d{2}$/)
    await userEvent.keyboard("{ArrowRight}")
    expect(await within(story).findByText("Total airtime")).toBeInTheDocument()
    await userEvent.click(within(story).getByRole("button", { name: "Top artist" }))
    expect(await within(story).findByText("Tame Impala")).toBeInTheDocument()
    await userEvent.click(within(story).getByRole("button", { name: "Close" }))
    await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull())
  })

  it("opens a custom range", async () => {
    const { calls } = mockFetch({ "GET /api/record": () => ({ body: fixture }) })
    renderWith(<RecordLauncher />)
    const from = screen.getByLabelText("From")
    await userEvent.clear(from)
    await userEvent.type(from, "2026-11-11")
    const to = screen.getByLabelText("To")
    await userEvent.clear(to)
    await userEvent.type(to, "2026-12-01")
    await userEvent.click(screen.getByRole("button", { name: "Open story" }))
    await screen.findByRole("dialog", { name: /^Track Record, / })
    expect(calls.some((c) => c.path === "/api/record?from=2026-11-11&to=2026-12-01")).toBe(true)
  })
})
