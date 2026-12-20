import { afterEach, beforeEach, describe, expect, it, vi } from "vitest"
import userEvent from "@testing-library/user-event"
import { screen, waitFor, within } from "@testing-library/react"
import { App } from "@/App"
import { suggestGenres } from "@/hooks/use-library"
import { mockFetch, person, queueBody, track } from "@/test/fetch"
import { renderWith } from "@/test/render"

const keyA = "a".repeat(64)
const keyB = "b".repeat(64)
const priya = person("priya", "Priya", { guest: false })
const people = { priya: { name: "Priya", guest: false }, sam: { name: "Sam", guest: false } }
const libraryTrack = (key: string, n: number, { track: fields, ...extra }: Record<string, unknown>) => ({
  key, genres: [], enrichment: "done", pinned: true, addedBy: "priya",
  addedAt: 0, count: 0, likedBy: [], recent: 0, available: true, collections: [], ...extra,
  track: track(n, fields as Record<string, unknown>),
})
const nightFerry = libraryTrack(keyA, 1, { track: { title: "Night Ferry" }, genres: ["House"], addedBy: "sam", addedAt: 10, count: 2, likedBy: ["priya", "sam"], recent: 5 })
const gullChoir = libraryTrack(keyB, 2, { track: { title: "Gull Choir" }, genres: ["Jazz"], addedBy: "priya", addedAt: 20 })
const fridayHouse = {
  id: "c1", kind: "playlist", mode: "synced", title: "Friday House", subtitle: "", link: "https://tidal.com/playlist/p1", service: "tidal",
  art: "", genres: ["House"], tracks: [keyA], createdBy: "priya", createdAt: 1, syncedAt: 1, syncError: "",
}

beforeEach(() => {
  vi.stubGlobal("matchMedia", () => ({ matches: false, addEventListener: vi.fn(), removeEventListener: vi.fn() }))
})
afterEach(() => vi.unstubAllGlobals())

const base = {
  "GET /api/player": () => ({ body: { status: "stop" } }),
  "GET /api/queue": () => ({ body: queueBody({ googleSignIn: true }) }),
  "GET /api/likes/mine": () => ({ body: { keys: [] } }),
  "GET /api/genres": () => ({ body: { genres: [{ name: "Jazz", uses: 5 }, { name: "House", uses: 3 }, { name: "Jazz House", uses: 1 }, { name: "Acid Jazz", uses: 0 }] } }),
}

const rowsOf = (list: HTMLElement) => within(list).getAllByRole("listitem").filter((row) => row.parentElement === list)
const sidebar = (panel: HTMLElement) => within(panel).getByRole("navigation", { name: "Library" })

describe("Library", () => {
  it("opens on genre crates and favourites, and moves between tracks, people, search and playlists", async () => {
    const user = userEvent.setup()
    mockFetch({
      ...base,
      "GET /api/library": () => ({ body: { tracks: [nightFerry, gullChoir], collections: [fridayHouse], people } }),
      "GET /api/search": () => ({ body: { tracks: [], folders: [] } }),
      "POST /api/me": () => ({ status: 400, body: { error: "Add your name first." } }),
    })
    renderWith(<App />)
    const trigger = screen.getByRole("button", { name: "Library" })
    await user.click(trigger)
    const panel = await screen.findByRole("dialog", { name: "Library" })
    const crates = await within(panel).findByRole("list", { name: "Genre crates" })
    expect(within(crates).getByRole("button", { name: /House/ })).toHaveTextContent("1 track")
    expect(within(panel).getByRole("list", { name: "Room favourites" })).toHaveTextContent("Night Ferry")

    await user.click(within(sidebar(panel)).getByRole("button", { name: /^Tracks/ }))
    const list = await within(panel).findByRole("list", { name: "Tracks" })
    expect(rowsOf(list)[0]).toHaveTextContent("Gull Choir")
    await user.click(within(panel).getByRole("radio", { name: "Most liked" }))
    expect(rowsOf(within(panel).getByRole("list", { name: "Tracks" }))[0]).toHaveTextContent("Night Ferry")

    await user.click(within(sidebar(panel)).getByRole("button", { name: "Priya" }))
    expect(await within(panel).findByRole("heading", { name: "Priya" })).toBeInTheDocument()
    expect(within(panel).getByRole("list", { name: "Added" })).toHaveTextContent("Gull Choir")
    expect(within(panel).getByRole("list", { name: "Liked" })).toHaveTextContent("Night Ferry")

    await user.type(within(panel).getByLabelText("Search"), "jazz")
    expect(within(panel).getByRole("radio", { name: /Sources/ })).toBeChecked()
    await user.click(within(panel).getByRole("radio", { name: /Library/ }))
    const found = await within(panel).findByRole("list", { name: "Library tracks" })
    expect(rowsOf(found)).toHaveLength(1)
    expect(rowsOf(found)[0]).toHaveTextContent("Gull Choir")

    await user.click(within(sidebar(panel)).getByRole("button", { name: /^Playlists/ }))
    expect(within(panel).getByLabelText("Search")).toHaveValue("")
    await user.click(await within(panel).findByRole("button", { name: /^Friday House/ }))
    expect(await within(panel).findByRole("heading", { name: "Friday House" })).toBeInTheDocument()
    expect(within(panel).getByText("Synced from Tidal")).toBeInTheDocument()
    expect(within(panel).queryByRole("button", { name: "More for Friday House" })).not.toBeInTheDocument()

    await user.keyboard("{Escape}")
    expect(trigger).toHaveFocus()
  })

  it("lets a signed-in person import a playlist with genres and manage it as its owner", async () => {
    const user = userEvent.setup()
    let collections: unknown[] = []
    const { calls } = mockFetch({
      ...base,
      "GET /api/library": () => ({ body: { tracks: [nightFerry], collections, people } }),
      "POST /api/me": () => ({ body: priya }),
      "POST /api/library/import": () => {
        collections = [{ ...fridayHouse, genres: ["Jazz House"] }]
        return { body: { collection: "c1", existing: false } }
      },
      "POST /api/library/collections/sync": () => ({ body: { collection: "c1" } }),
    })
    renderWith(<App />, { identity: priya })
    await user.click(screen.getByRole("button", { name: "Library" }))
    const panel = await screen.findByRole("dialog", { name: "Library" })
    await user.click(await within(panel).findByRole("button", { name: "Import a link" }))
    await user.type(within(panel).getByRole("textbox", { name: "Link" }), "https://tidal.com/playlist/p1")
    const genres = within(panel).getByRole("combobox", { name: "Genres" })
    await user.type(genres, "jazz h")
    await user.click(await screen.findByRole("option", { name: "Jazz House" }))
    await user.click(within(panel).getByRole("button", { name: "Import" }))

    expect(calls.find((call) => call.path === "/api/library/import")?.body)
      .toMatchObject({ url: "https://tidal.com/playlist/p1", mode: "synced", genres: ["Jazz House"] })
    expect(await within(panel).findByRole("heading", { name: "Friday House" })).toBeInTheDocument()
    await user.click(within(panel).getByRole("button", { name: "More for Friday House" }))
    await user.click(await screen.findByRole("menuitem", { name: "Sync now" }))
    await waitFor(() => expect(calls.some((call) => call.path === "/api/library/collections/sync")).toBe(true))
    await user.click(within(panel).getByRole("button", { name: "More for Friday House" }))
    expect(await screen.findByRole("menuitem", { name: "Detach" })).toBeInTheDocument()
  })

  it("removes a track from anywhere in the library, with undo", async () => {
    const user = userEvent.setup()
    let removed: string[] = []
    const { calls } = mockFetch({
      ...base,
      "GET /api/library": () => ({ body: { tracks: [nightFerry, gullChoir].filter((item) => !removed.includes(item.key)), collections: [], people } }),
      "POST /api/me": () => ({ body: priya }),
      "POST /api/library/tracks/remove": (call) => { removed = [String(call.body?.key)]; return { body: { removed } } },
      "POST /api/library/tracks/restore": () => { removed = []; return { body: { restored: [keyB] } } },
    })
    renderWith(<App />, { identity: priya })
    await user.click(screen.getByRole("button", { name: "Library" }))
    const panel = await screen.findByRole("dialog", { name: "Library" })
    await user.click(within(sidebar(panel)).getByRole("button", { name: /^Tracks/ }))
    await user.click(await within(panel).findByRole("button", { name: "More for Gull Choir" }))
    await user.click(await screen.findByRole("menuitem", { name: "Remove from library" }))
    await waitFor(() => expect(within(panel).queryByText("Gull Choir")).toBeNull())
    expect(calls.find((call) => call.path === "/api/library/tracks/remove")?.body).toMatchObject({ key: keyB })

    await user.click(await screen.findByRole("button", { name: "Undo" }))
    await waitFor(() => expect(calls.find((call) => call.path === "/api/library/tracks/restore")?.body).toMatchObject({ keys: [keyB] }))
    expect(await within(panel).findByText("Gull Choir")).toBeInTheDocument()
  })
})

describe("suggestGenres", () => {
  const vocabulary = [
    { name: "Jazz", parent: "", custom: false, uses: 5 },
    { name: "Acid Jazz", parent: "Jazz", custom: false, uses: 9 },
    { name: "Jazz House", parent: "House", custom: false, uses: 1 },
    { name: "House", parent: "", custom: false, uses: 3 },
  ]
  it("puts names starting with the text first, then other matches, each by use", () => {
    expect(suggestGenres(vocabulary, "jazz", [])).toEqual(["Jazz", "Jazz House", "Acid Jazz"])
    expect(suggestGenres(vocabulary, "", ["Acid Jazz"])).toEqual(["Jazz", "House", "Jazz House"])
  })
})
