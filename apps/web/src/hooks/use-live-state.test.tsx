import { act, renderHook, waitFor } from "@testing-library/react"
import { afterEach, describe, expect, it, vi } from "vitest"
import { Providers, testClient } from "@/test/render"
import { mockFetch } from "@/test/fetch"
import { saveSessionToken } from "@/lib/api/identity"
import { INSTANCE_KEY, LIVE_INSTANCE_KEY, LIVE_KEY, PLAYER_CONNECTION_KEY, LIBRARY_KEY, VOTES_KEY, useLiveState } from "./use-live-state"

class Stream extends EventTarget {
  static instances: Stream[] = []
  onerror: (() => void) | null = null
  closed = false
  url: string
  constructor(url: string) { super(); this.url = url; Stream.instances.push(this) }
  close() { this.closed = true }
  state(value: object) { this.dispatchEvent(new MessageEvent("state", { data: JSON.stringify(value) })) }
}
afterEach(() => { vi.unstubAllGlobals(); saveSessionToken(""); Stream.instances = [] })
const event = (revision: number, extra = {}) => ({ version: 1, instance: "server-a", revision, ...extra })
function setup() {
  vi.stubGlobal("EventSource", Stream)
  const client = testClient()
  const hook = renderHook(() => useLiveState(), { wrapper: ({ children }) => <Providers client={client}>{children}</Providers> })
  return { client, hook, source: Stream.instances[0] }
}
describe("server push cache", () => {
  it("applies an initial snapshot, ignores old revisions, and accepts server restarts", async () => {
    const { client, source } = setup()
    act(() => source.state(event(5, { player: { status: "play", title: "Current", sequence: 5 }, queue: { queue: [], sources: [] }, connection: { connected: true } })))
    await waitFor(() => expect(client.getQueryData(LIVE_KEY)).toBe(true))
    expect(client.getQueryData(LIVE_INSTANCE_KEY)).toBe("server-a")
    expect(client.getQueryData(["player"])).toMatchObject({ title: "Current" })
    act(() => source.state(event(4, { player: { title: "Old" } })))
    await act(async () => { await Promise.resolve() })
    expect(client.getQueryData(["player"])).toMatchObject({ title: "Current" })
    act(() => source.state({ ...event(1, { player: { title: "Restart" } }), instance: "server-b" }))
    await waitFor(() => expect(client.getQueryData(["player"])).toMatchObject({ title: "Restart" }))
    expect(client.getQueryData(LIVE_INSTANCE_KEY)).toBe("server-b")
  })
  it("writes the instance settings, never an older revision over a newer one", async () => {
    const { client, source } = setup()
    client.setQueryData(INSTANCE_KEY, { revision: 4, room: "studio" })
    act(() => source.state(event(1, { settings: { revision: 3, values: { "terms.room": "stale" } } })))
    await waitFor(() => expect(client.getQueryData(LIVE_KEY)).toBe(true))
    expect(client.getQueryData(INSTANCE_KEY)).toMatchObject({ room: "studio" })
    act(() => source.state(event(2, { settings: { revision: 5, values: { "terms.room": "office", "features.vibes": false } } })))
    await waitFor(() => expect(client.getQueryData(INSTANCE_KEY)).toMatchObject({ revision: 5, room: "office", vibes: false, guests: true }))
  })
  it("does not replace queue data for a player-only update", async () => {
    const { client, source } = setup()
    const queue = { sentinel: true }; client.setQueryData(["queue"], queue)
    act(() => source.state(event(1, { player: { title: "Song", seek: 3000 } })))
    await waitFor(() => expect(client.getQueryData(["player"])).toMatchObject({ seek: 3000 }))
    expect(client.getQueryData(["queue"])).toBe(queue)
  })
  it("keeps fallback polling enabled after disconnect and cleans up on unmount", async () => {
    const { client, source, hook } = setup()
    act(() => source.state(event(1, { connection: { connected: false } })))
    await waitFor(() => expect(client.getQueryData(PLAYER_CONNECTION_KEY)).toBe(false))
    act(() => source.state(event(2, { queue: { queue: [] } })))
    await act(async () => { await Promise.resolve() })
    expect(client.getQueryData(LIVE_KEY)).toBe(true)
    expect(client.getQueryData(LIVE_INSTANCE_KEY)).toBe("server-a")
    act(() => source.onerror?.())
    expect(client.getQueryData(LIVE_KEY)).toBe(false)
    expect(client.getQueryData(LIVE_INSTANCE_KEY)).toBeNull()
    hook.unmount(); expect(source.closed).toBe(true)
  })
  it("keeps the catalogue independent of votes and recovers a missing delta baseline", async () => {
    const { client, source } = setup()
    act(() => source.state(event(5, { baseRevision: -1, libraryTracks: [], libraryCollections: [], libraryPeople: {} })))
    await waitFor(() => expect(client.getQueryData(LIBRARY_KEY)).toMatchObject({ tracks: [] }))
    const library = client.getQueryData(LIBRARY_KEY)
    act(() => source.state(event(8, { baseRevision: 5, votes: { votes: { track: { people: ["member"], recent: 10 } }, people: {} } })))
    await waitFor(() => expect(client.getQueryData(VOTES_KEY)).toMatchObject({ votes: { track: { people: ["member"] } } }))
    expect(client.getQueryData(LIBRARY_KEY)).toBe(library)
    act(() => source.state(event(10, { baseRevision: 9, libraryTracksDelta: { upsert: [], remove: ["track"] } })))
    await waitFor(() => expect(source.closed).toBe(true))
    const restarted = Stream.instances[1]
    act(() => restarted.state(event(11, { baseRevision: -1, libraryTracks: [], libraryCollections: [], libraryPeople: {} })))
    await waitFor(() => expect(client.getQueryData(LIVE_KEY)).toBe(true))
  })

  it("cancels an older HTTP snapshot before applying a live queue", async () => {
    const { client, source } = setup()
    let finish: (data: { queue: unknown[] }) => void = () => undefined
    const response = client.fetchQuery({ queryKey: ["queue"], queryFn: () => new Promise<{ queue: unknown[] }>((resolve) => { finish = resolve }) })
    void response.catch(() => undefined)
    act(() => source.state(event(1, { baseRevision: -1, queue: { queue: [], sources: ["tidal"] } })))
    await waitFor(() => expect(client.getQueryData(["queue"])).toMatchObject({ sources: ["tidal"] }))
    await act(() => { finish({ queue: ["old"] }); return Promise.resolve() })
    expect(client.getQueryData(["queue"])).toMatchObject({ queue: [], sources: ["tidal"] })
  })

  it("gets a complete snapshot on foregrounding and drops frames from the old stream", async () => {
    const { client, source } = setup()
    act(() => source.state(event(4, { baseRevision: -1, player: { title: "Before background" } })))
    await waitFor(() => expect(client.getQueryData(["player"])).toMatchObject({ title: "Before background" }))
    act(() => {
      document.dispatchEvent(new Event("visibilitychange"))
      source.state(event(5, { baseRevision: 4, player: { title: "Obsolete" } }))
    })
    expect(source.closed).toBe(true)
    const foreground = Stream.instances[1]
    act(() => foreground.state({ ...event(1, { baseRevision: -1, player: { title: "After restart" } }), instance: "server-b" }))
    await waitFor(() => expect(client.getQueryData(["player"])).toMatchObject({ title: "After restart" }))
  })

  it("opens the stream with a single-use ticket when signed in, and gets a new one to reconnect", async () => {
    saveSessionToken("session-token")
    let issued = 0
    const { calls } = mockFetch({ "POST /api/events/ticket": () => ({ body: { ticket: `ticket-${++issued}`, expiresIn: 60 } }) })
    setup()
    await waitFor(() => expect(Stream.instances).toHaveLength(1))
    const first = Stream.instances[0]
    expect(first.url).toBe("/api/events?ticket=ticket-1")
    expect(first.url).not.toContain("session-token")
    expect(calls[0]).toMatchObject({ method: "POST", path: "/api/events/ticket" })
    act(() => first.onerror?.())
    expect(first.closed).toBe(true)
    await waitFor(() => expect(Stream.instances).toHaveLength(2), { timeout: 2000 })
    expect(Stream.instances[1].url).toBe("/api/events?ticket=ticket-2")
  })
})
